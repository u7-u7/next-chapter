package main

import (
	"crypto/sha256"
	"debug/elf"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"
)

const maxStructuralBytes = 64 << 20

func targetMachine(target string) (elf.Machine, error) {
	switch target {
	case "aarch64-unknown-linux-gnu", "aarch64-unknown-linux-musl":
		return elf.EM_AARCH64, nil
	case "x86_64-unknown-linux-gnu", "x86_64-unknown-linux-musl":
		return elf.EM_X86_64, nil
	default:
		return elf.EM_NONE, fmt.Errorf("unsupported Linux target %q", target)
	}
}

// Bound tables before debug/elf reads section names or symbol strings into
// memory. Native code/data and embedded IR are never loaded wholesale.
func checkELFLayout(r *io.SectionReader, machine elf.Machine) error {
	var header [64]byte
	if _, err := r.ReadAt(header[:], 0); err != nil || string(header[:4]) != "\x7fELF" {
		return fmt.Errorf("expected native ELF, not bitcode or an unknown object")
	}
	bo := binary.LittleEndian
	if header[4] != byte(elf.ELFCLASS64) || header[5] != byte(elf.ELFDATA2LSB) || header[6] != byte(elf.EV_CURRENT) || bo.Uint32(header[20:]) != uint32(elf.EV_CURRENT) {
		return fmt.Errorf("unsupported ELF class, byte order or version")
	}
	if bo.Uint16(header[16:]) != uint16(elf.ET_REL) || bo.Uint16(header[18:]) != uint16(machine) || bo.Uint16(header[56:]) != 0 {
		return fmt.Errorf("expected relocatable ELF for %s without program headers", machine)
	}
	offset := bo.Uint64(header[40:])
	count := uint64(bo.Uint16(header[60:]))
	if bo.Uint16(header[52:]) != 64 || bo.Uint16(header[58:]) != 64 || offset > uint64(r.Size()) || uint64(r.Size())-offset < 64 {
		return fmt.Errorf("invalid ELF section layout")
	}
	var section [64]byte
	if _, err := r.ReadAt(section[:], int64(offset)); err != nil {
		return err
	}
	if count == 0 {
		count = bo.Uint64(section[32:])
	}
	if count == 0 || count > 1<<18 || count > (uint64(r.Size())-offset)/64 {
		return fmt.Errorf("invalid or excessive ELF section count")
	}
	var structural uint64
	for i := uint64(0); i < count; i++ {
		if _, err := r.ReadAt(section[:], int64(offset+i*64)); err != nil {
			return err
		}
		typ, flags := elf.SectionType(bo.Uint32(section[4:])), elf.SectionFlag(bo.Uint64(section[8:]))
		start, size := bo.Uint64(section[24:]), bo.Uint64(section[32:])
		if typ != elf.SHT_NOBITS && (start > uint64(r.Size()) || size > uint64(r.Size())-start) {
			return fmt.Errorf("section outside ELF object")
		}
		if typ == elf.SHT_STRTAB || typ == elf.SHT_SYMTAB || typ == elf.SHT_DYNSYM || typ == elf.SHT_SYMTAB_SHNDX {
			if size > maxStructuralBytes || structural > maxStructuralBytes-size || flags&elf.SHF_COMPRESSED != 0 {
				return fmt.Errorf("excessive or compressed ELF structural table")
			}
			structural += size
		}
		if typ == elf.SHT_SYMTAB && (bo.Uint64(section[56:]) != 24 || size%24 != 0) {
			return fmt.Errorf("invalid ELF symbol table")
		}
		if typ == elf.SHT_SYMTAB && size/24 > 1<<20 {
			return fmt.Errorf("excessive ELF symbol count")
		}
	}
	index := uint64(bo.Uint16(header[62:]))
	if index == uint64(elf.SHN_XINDEX) {
		if _, err := r.ReadAt(section[:], int64(offset)); err != nil {
			return err
		}
		index = uint64(bo.Uint32(section[40:]))
	}
	if index >= count {
		return fmt.Errorf("invalid section-name table index")
	}
	return checkSectionNames(r, offset, count, index)
}

func isOtherLTO(name string) bool {
	return strings.HasPrefix(name, ".gnu.lto_") || strings.HasPrefix(name, ".gnu.debuglto_") || strings.HasPrefix(name, ".llvm.lto")
}

type objectProof struct {
	digest     [sha256.Size]byte
	components [3][sha256.Size]byte
	metadata   int
	empty      bool
}

func inspectELF(r *io.SectionReader, machine elf.Machine, allowMetadata bool) (objectProof, error) {
	if err := checkELFLayout(r, machine); err != nil {
		return objectProof{}, err
	}
	f, err := elf.NewFile(r)
	if err != nil {
		return objectProof{}, err
	}
	if err := checkSymbolNames(r, f); err != nil {
		return objectProof{}, err
	}
	keys := make([]string, len(f.Sections))
	var parts []string
	metadata, nativeCode := 0, false
	for i, section := range f.Sections {
		if isOtherLTO(section.Name) {
			return objectProof{}, fmt.Errorf("unsupported LTO section %q", section.Name)
		}
		if section.Name == ".llvmbc" || section.Name == ".llvmcmd" {
			if !allowMetadata || section.Type != elf.SHT_PROGBITS || section.Flags&(elf.SHF_ALLOC|elf.SHF_EXECINSTR) != 0 {
				return objectProof{}, fmt.Errorf("unsafe LLVM metadata section %q", section.Name)
			}
			metadata++
			keys[i] = "removed LLVM metadata"
			continue
		}
		if section.Flags&elf.SHF_ALLOC != 0 {
			if section.Flags&elf.SHF_COMPRESSED != 0 {
				return objectProof{}, fmt.Errorf("compressed native section")
			}
			keys[i], err = sectionKey(r, section)
			if err != nil {
				return objectProof{}, err
			}
			parts = append(parts, fmt.Sprintf("allocated:%d:%s", len(parts), keys[i]))
			if section.Flags&elf.SHF_EXECINSTR != 0 && section.Size != 0 && section.Type == elf.SHT_PROGBITS {
				nativeCode = true
			}
		}
	}
	symbols, err := inspectSymbols(r, f, keys)
	if err != nil {
		return objectProof{}, err
	}
	// Rust's staticlib also contains native data-only objects (for example the
	// compiler-builtins square-root table). Require real code or bounded object
	// definitions backed by allocated data, never an ELF shell containing only IR.
	nativeEmpty := symbols.emptySymbols && emptySections(f)
	if metadata != 0 && !nativeCode && !symbols.nativeData && !nativeEmpty {
		return objectProof{}, fmt.Errorf("LLVM metadata has no native code/data counterpart")
	}
	components := [3][sha256.Size]byte{proofDigest(parts), proofDigest(symbols.external)}
	parts = append(parts, symbols.external...)
	relocations, err := inspectRelocations(r, f, keys, symbols.keys, symbols.table)
	if err != nil {
		return objectProof{}, err
	}
	parts = append(parts, relocations...)
	components[2] = proofDigest(relocations)
	return objectProof{proofDigest(parts), components, metadata, nativeEmpty}, nil
}

func proofDigest(parts []string) [sha256.Size]byte {
	sort.Strings(parts)
	hash := sha256.New()
	for _, part := range parts {
		fmt.Fprintf(hash, "%d:%s\n", len(part), part)
	}
	var digest [sha256.Size]byte
	copy(digest[:], hash.Sum(nil))
	return digest
}

func sectionKey(r *io.SectionReader, section *elf.Section) (string, error) {
	entrySize := section.Entsize
	if section.Type == elf.SHT_INIT_ARRAY {
		// ELF64 initialization arrays contain fixed-width function pointers.
		// LLVM emits zero while BFD materializes eight; canonicalize only
		// those representations, preserving every other header/payload field.
		if (entrySize != 0 && entrySize != 8) || section.Size%8 != 0 || section.Addralign < 8 || section.Addralign&(section.Addralign-1) != 0 || section.Addr%8 != 0 || section.Flags&elf.SHF_ALLOC == 0 {
			return "", fmt.Errorf("invalid ELF64 initialization array layout")
		}
		entrySize = 8
	}
	hash := sha256.New()
	if section.Type != elf.SHT_NOBITS {
		if _, err := io.Copy(hash, io.NewSectionReader(r, int64(section.Offset), int64(section.Size))); err != nil {
			return "", err
		}
	}
	key := fmt.Sprintf("section:%q:%d:%d:%d:%d:%d:%d:%x", section.Name, section.Type, section.Flags, section.Addr, section.Size, section.Addralign, entrySize, hash.Sum(nil))
	return fingerprint(key), nil
}

type symbolProof struct {
	keys         []string
	external     []string
	table        int
	nativeData   bool
	emptySymbols bool
}

func emptySymbol(symbol elf.Symbol, f *elf.File) bool {
	if elf.ST_BIND(symbol.Info) != elf.STB_LOCAL || symbol.Size != 0 {
		return false
	}
	switch elf.ST_TYPE(symbol.Info) {
	case elf.STT_FILE:
		return symbol.Section == elf.SHN_ABS && symbol.Value == 0
	case elf.STT_SECTION:
		return symbol.Name == "" && symbol.Section != elf.SHN_UNDEF && uint64(symbol.Section) < uint64(len(f.Sections)) && symbol.Value == 0
	case elf.STT_NOTYPE:
		mapping := symbol.Name == "$d" || symbol.Name == "$x" || strings.HasPrefix(symbol.Name, "$d.") || strings.HasPrefix(symbol.Name, "$x.")
		return mapping && symbol.Section != elf.SHN_UNDEF && uint64(symbol.Section) < uint64(len(f.Sections)) && symbol.Value <= f.Sections[symbol.Section].Size
	}
	return false
}

// LLVM emits native-empty compiler-builtins CGU placeholders. A zero-sized AX
// .text header is legitimate; no payload, function, external reference,
// relocation or archive-index reference may be inferred away as an empty CGU.
func emptySections(f *elf.File) bool {
	for i, section := range f.Sections {
		if (section.Flags&(elf.SHF_ALLOC|elf.SHF_EXECINSTR) != 0 || section.Type == elf.SHT_NOBITS) && section.Size != 0 {
			return false
		}
		switch section.Type {
		case elf.SHT_NULL:
			if i != 0 {
				return false
			}
		case elf.SHT_STRTAB:
			if section.Name != ".strtab" && section.Name != ".shstrtab" {
				return false
			}
		case elf.SHT_SYMTAB, elf.SHT_SYMTAB_SHNDX:
		case elf.SHT_REL, elf.SHT_RELA:
			if section.Size != 0 {
				return false
			}
		case elf.SHT_NOBITS:
			if section.Name != ".bss" {
				return false
			}
		case elf.SHT_PROGBITS:
			switch section.Name {
			case ".llvmbc", ".llvmcmd", ".comment":
			case ".text", ".data", ".note.GNU-stack":
				if section.Size != 0 {
					return false
				}
			default:
				return false
			}
		default:
			return false
		}
	}
	return true
}

func inspectSymbols(r *io.SectionReader, f *elf.File, sectionKeys []string) (symbolProof, error) {
	proof := symbolProof{keys: []string{"null"}, table: -1, emptySymbols: true}
	dataSections := make(map[string]uint64)
	executable := make(map[string]uint64)
	for i, section := range f.Sections {
		if section.Type == elf.SHT_SYMTAB {
			if proof.table != -1 {
				return proof, fmt.Errorf("multiple ELF symbol tables")
			}
			proof.table = i
		}
		if section.Flags&elf.SHF_ALLOC != 0 && section.Size != 0 && (section.Type == elf.SHT_PROGBITS || section.Type == elf.SHT_NOBITS) {
			dataSections[sectionKeys[i]] = section.Size
		}
		if section.Flags&(elf.SHF_ALLOC|elf.SHF_EXECINSTR) == elf.SHF_ALLOC|elf.SHF_EXECINSTR && section.Type == elf.SHT_PROGBITS && section.Size != 0 {
			executable[sectionKeys[i]] = section.Size
		}
	}
	symbols, err := f.Symbols()
	if errors.Is(err, elf.ErrNoSymbols) {
		return proof, nil
	}
	if err != nil {
		return proof, err
	}
	// debug/elf omits the first null symbol; relocation indexes include it.
	for i, symbol := range symbols {
		section, err := symbolSection(r, f, sectionKeys, proof.table, i+1, symbol.Section)
		if err != nil {
			return proof, err
		}
		key := fmt.Sprintf("symbol:%q:%d:%d:%d:%d:%q", symbol.Name, symbol.Info, symbol.Other, symbol.Value, symbol.Size, section)
		key = fingerprint(key)
		if section == "removed LLVM metadata" {
			key = section
		}
		proof.keys = append(proof.keys, key)
		if !emptySymbol(symbol, f) {
			proof.emptySymbols = false
		}
		if size, ok := dataSections[section]; ok && elf.ST_TYPE(symbol.Info) == elf.STT_OBJECT && symbol.Size > 0 && symbol.Value <= size && symbol.Size <= size-symbol.Value {
			proof.nativeData = true
		}
		if elf.ST_BIND(symbol.Info) != elf.STB_LOCAL {
			if section == "removed LLVM metadata" {
				return proof, fmt.Errorf("external symbol references LLVM metadata")
			}
			kind := elf.ST_TYPE(symbol.Info)
			if symbol.Section != elf.SHN_UNDEF && (kind == elf.STT_FUNC || kind == elf.STT_GNU_IFUNC) {
				size, ok := executable[section]
				// A zero-sized alias must still point inside native code, rather
				// than an empty section or its one-past-the-end address.
				if !ok || symbol.Value >= size || symbol.Size > size-symbol.Value {
					return proof, fmt.Errorf("external function has no bounded native implementation")
				}
			}
			proof.external = append(proof.external, key)
		}
	}
	return proof, nil
}

func symbolSection(r *io.SectionReader, f *elf.File, keys []string, symtab, ordinal int, index elf.SectionIndex) (string, error) {
	value := uint32(index)
	if index == elf.SHN_XINDEX {
		found := false
		for _, section := range f.Sections {
			if section.Type == elf.SHT_SYMTAB_SHNDX && int(section.Link) == symtab {
				var raw [4]byte
				if found || uint64(ordinal+1)*4 > section.Size {
					return "", fmt.Errorf("invalid extended symbol section table")
				}
				if _, err := r.ReadAt(raw[:], int64(section.Offset)+int64(ordinal)*4); err != nil {
					return "", err
				}
				value, found = binary.LittleEndian.Uint32(raw[:]), true
			}
		}
		if !found {
			return "", fmt.Errorf("missing extended symbol section table")
		}
	} else if index == elf.SHN_UNDEF || index == elf.SHN_ABS || index == elf.SHN_COMMON {
		return fmt.Sprintf("special:%d", index), nil
	}
	if uint64(value) >= uint64(len(f.Sections)) {
		return "", fmt.Errorf("invalid symbol section")
	}
	if keys[value] == "" {
		var err error
		keys[value], err = sectionKey(r, f.Sections[value])
		if err != nil {
			return "", err
		}
	}
	return keys[value], nil
}

// Relocation section indexes can change after objcopy removes sections. Compare
// their native target and referenced symbol semantics rather than raw indexes.
func inspectRelocations(r *io.SectionReader, f *elf.File, keys, symbols []string, symtab int) ([]string, error) {
	var parts []string
	for _, section := range f.Sections {
		if section.Type != elf.SHT_REL && section.Type != elf.SHT_RELA {
			continue
		}
		if uint64(section.Info) >= uint64(len(f.Sections)) {
			return nil, fmt.Errorf("invalid relocation target")
		}
		if f.Sections[section.Info].Flags&elf.SHF_ALLOC == 0 {
			continue
		}
		width := uint64(16)
		if section.Type == elf.SHT_RELA {
			width = 24
		}
		if int(section.Link) != symtab || section.Entsize != width || section.Size%width != 0 {
			return nil, fmt.Errorf("invalid native relocation table")
		}
		if section.Size/width > 1<<20 {
			return nil, fmt.Errorf("excessive native relocations")
		}
		for offset := uint64(0); offset < section.Size; offset += width {
			var raw [24]byte
			if _, err := r.ReadAt(raw[:width], int64(section.Offset+offset)); err != nil {
				return nil, err
			}
			info := binary.LittleEndian.Uint64(raw[8:])
			index := info >> 32
			if index >= uint64(len(symbols)) || symbols[index] == "removed LLVM metadata" {
				return nil, fmt.Errorf("native relocation references invalid or removed symbol")
			}
			parts = append(parts, fmt.Sprintf("relocation:%d:%q:%d:%d:%q:%x", len(parts), keys[section.Info], binary.LittleEndian.Uint64(raw[:]), uint32(info), symbols[index], raw[16:width]))
		}
	}
	return parts, nil
}

func fingerprint(value string) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(value)))
}
