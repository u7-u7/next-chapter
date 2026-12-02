package main

import (
	"bufio"
	"bytes"
	"debug/elf"
	"encoding/binary"
	"fmt"
	"io"
)

type nameBudget struct {
	data  []byte
	seen  map[uint32]int
	total int
}

func (b *nameBudget) add(offset uint32) error {
	length, ok := b.seen[offset]
	if !ok {
		if uint64(offset) >= uint64(len(b.data)) {
			return fmt.Errorf("name outside ELF string table")
		}
		length = bytes.IndexByte(b.data[offset:], 0)
		if length < 0 || length > maxMemberName {
			return fmt.Errorf("unterminated or excessive ELF name")
		}
		b.seen[offset] = length
	}
	if length > maxStructuralBytes-b.total {
		return fmt.Errorf("excessive repeated ELF names")
	}
	b.total += length
	return nil
}

func stringTable(r *io.SectionReader, offset, size uint64) (nameBudget, error) {
	budget := nameBudget{seen: make(map[uint32]int)}
	if size == 0 || size > maxStructuralBytes || offset > uint64(r.Size()) || size > uint64(r.Size())-offset {
		return budget, fmt.Errorf("invalid ELF string table")
	}
	budget.data = make([]byte, size)
	_, err := r.ReadAt(budget.data, int64(offset))
	return budget, err
}

func checkSectionNames(r *io.SectionReader, offset, count, index uint64) error {
	var header [64]byte
	if _, err := r.ReadAt(header[:], int64(offset+index*64)); err != nil {
		return err
	}
	if elf.SectionType(binary.LittleEndian.Uint32(header[4:])) != elf.SHT_STRTAB {
		return fmt.Errorf("section-name table is not a string table")
	}
	budget, err := stringTable(r, binary.LittleEndian.Uint64(header[24:]), binary.LittleEndian.Uint64(header[32:]))
	if err != nil {
		return err
	}
	for i := uint64(0); i < count; i++ {
		if _, err := r.ReadAt(header[:], int64(offset+i*64)); err != nil {
			return err
		}
		if err := budget.add(binary.LittleEndian.Uint32(header[:])); err != nil {
			return err
		}
	}
	return nil
}

func checkSymbolNames(r *io.SectionReader, f *elf.File) error {
	for _, section := range f.Sections {
		if section.Type != elf.SHT_SYMTAB {
			continue
		}
		if uint64(section.Link) >= uint64(len(f.Sections)) || f.Sections[section.Link].Type != elf.SHT_STRTAB {
			return fmt.Errorf("invalid ELF symbol string table")
		}
		strings := f.Sections[section.Link]
		budget, err := stringTable(r, strings.Offset, strings.Size)
		if err != nil {
			return err
		}
		reader := bufio.NewReader(io.NewSectionReader(r, int64(section.Offset), int64(section.Size)))
		for i := uint64(0); i < section.Size/24; i++ {
			var raw [24]byte
			if _, err := io.ReadFull(reader, raw[:]); err != nil {
				return err
			}
			if err := budget.add(binary.LittleEndian.Uint32(raw[:])); err != nil {
				return err
			}
		}
	}
	return nil
}
