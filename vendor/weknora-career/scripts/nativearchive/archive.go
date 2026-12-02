package main

import (
	"bufio"
	"crypto/sha256"
	"debug/elf"
	"encoding/binary"
	"fmt"
	"io"
	"os"
	"sort"
	"strconv"
	"strings"
)

const maxMemberName = 64 << 10

type memberProof struct {
	name       string
	digest     [sha256.Size]byte
	components [3][sha256.Size]byte
	empty      bool
}

type archiveProof struct {
	members  []memberProof
	metadata int
	empty    int
	index    [sha256.Size]byte
}

type region struct{ offset, size int64 }

type archiveReader struct {
	file       *os.File
	size       int64
	longNames  *region
	index      *region
	indexWidth int64
	headers    map[uint64]int
	proof      archiveProof
	nameBytes  int
}

func inspectArchive(path string, machine elf.Machine, allowMetadata bool) (archiveProof, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return archiveProof{}, err
	}
	if !info.Mode().IsRegular() {
		return archiveProof{}, fmt.Errorf("archive must be a regular file")
	}
	f, err := os.Open(path)
	if err != nil {
		return archiveProof{}, err
	}
	defer f.Close()
	r := archiveReader{file: f, size: info.Size(), headers: make(map[uint64]int)}
	r.proof.index = sha256.Sum256(nil)
	var magic [8]byte
	if _, err := f.ReadAt(magic[:], 0); err != nil || string(magic[:]) != "!<arch>\n" {
		return r.proof, fmt.Errorf("only a normal GNU archive is accepted")
	}
	for offset := int64(8); offset < r.size; {
		next, err := r.member(offset, machine, allowMetadata)
		if err != nil {
			return r.proof, err
		}
		offset = next
	}
	if len(r.proof.members) == 0 {
		return r.proof, fmt.Errorf("archive contains no native objects")
	}
	if err := r.validateIndex(); err != nil {
		return r.proof, err
	}
	return r.proof, nil
}

func (r *archiveReader) member(offset int64, machine elf.Machine, allowMetadata bool) (int64, error) {
	var header [60]byte
	if offset > r.size-60 {
		return 0, fmt.Errorf("truncated archive header")
	}
	if _, err := r.file.ReadAt(header[:], offset); err != nil || string(header[58:]) != "`\n" {
		return 0, fmt.Errorf("invalid archive header")
	}
	size, err := strconv.ParseInt(strings.TrimSpace(string(header[48:58])), 10, 64)
	if err != nil || size < 0 || size > r.size-offset-60 {
		return 0, fmt.Errorf("invalid archive member size")
	}
	body := region{offset + 60, size}
	name := strings.TrimSpace(string(header[:16]))
	switch name {
	case "/", "/SYM64/":
		if offset != 8 || r.index != nil {
			return 0, fmt.Errorf("unexpected GNU symbol table")
		}
		r.index = &body
		r.indexWidth = 4
		if name == "/SYM64/" {
			r.indexWidth = 8
		}
	case "//":
		if r.longNames != nil || len(r.proof.members) != 0 {
			return 0, fmt.Errorf("unexpected GNU name table")
		}
		r.longNames = &body
	default:
		name, err = r.memberName(name)
		if err != nil {
			return 0, err
		}
		if len(name) > maxStructuralBytes-r.nameBytes || len(r.proof.members) >= 1<<20 {
			return 0, fmt.Errorf("excessive archive member metadata")
		}
		r.nameBytes += len(name)
		proof, err := inspectELF(io.NewSectionReader(r.file, body.offset, body.size), machine, allowMetadata)
		if err != nil {
			return 0, fmt.Errorf("member %q: %w", name, err)
		}
		r.headers[uint64(offset)] = len(r.proof.members)
		r.proof.members = append(r.proof.members, memberProof{name, proof.digest, proof.components, proof.empty})
		r.proof.metadata += proof.metadata
		if proof.empty {
			r.proof.empty++
		}
	}
	next := body.offset + body.size
	if next&1 != 0 {
		var pad [1]byte
		if next >= r.size {
			return 0, fmt.Errorf("missing archive alignment byte")
		}
		if _, err := r.file.ReadAt(pad[:], next); err != nil || pad[0] != '\n' {
			return 0, fmt.Errorf("invalid archive alignment byte")
		}
		next++
	}
	return next, nil
}

func (r *archiveReader) memberName(raw string) (string, error) {
	if strings.HasPrefix(raw, "/") {
		offset, err := strconv.ParseInt(strings.TrimPrefix(raw, "/"), 10, 64)
		if err != nil || r.longNames == nil || offset < 0 || offset >= r.longNames.size {
			return "", fmt.Errorf("invalid GNU long member name")
		}
		if offset > 0 {
			var prior [1]byte
			if _, err := r.file.ReadAt(prior[:], r.longNames.offset+offset-1); err != nil || prior[0] != '\n' {
				return "", fmt.Errorf("GNU name does not start at an entry")
			}
		}
		reader := bufio.NewReader(io.NewSectionReader(r.file, r.longNames.offset+offset, r.longNames.size-offset))
		name, err := readName(reader, '\n')
		if err != nil || !strings.HasSuffix(name, "/") {
			return "", fmt.Errorf("invalid GNU name table entry")
		}
		name = strings.TrimSuffix(name, "/")
		if name == "" {
			return "", fmt.Errorf("empty GNU member name")
		}
		return name, nil
	}
	if !strings.HasSuffix(raw, "/") || strings.HasPrefix(raw, "#1/") {
		return "", fmt.Errorf("non-GNU archive member name")
	}
	name := strings.TrimSuffix(raw, "/")
	if name == "" || strings.ContainsAny(name, "\x00\r\n") {
		return "", fmt.Errorf("invalid member name")
	}
	return name, nil
}

func readName(r *bufio.Reader, end byte) (string, error) {
	var name []byte
	for len(name) <= maxMemberName {
		b, err := r.ReadByte()
		if err != nil {
			return "", err
		}
		if b == end {
			return string(name), nil
		}
		if b == 0 || b == '\r' || b == '\n' {
			return "", fmt.Errorf("invalid name byte")
		}
		name = append(name, b)
	}
	return "", fmt.Errorf("name too long")
}

func (r *archiveReader) validateIndex() error {
	if r.index == nil {
		return nil
	}
	if r.index.size < r.indexWidth || r.index.size > maxStructuralBytes {
		return fmt.Errorf("invalid or excessive GNU symbol table size")
	}
	reader := bufio.NewReader(io.NewSectionReader(r.file, r.index.offset, r.index.size))
	count, err := readIndexWord(reader, r.indexWidth)
	if err != nil || count > 1<<20 || count > uint64((r.index.size-r.indexWidth)/r.indexWidth) {
		return fmt.Errorf("invalid GNU symbol table size")
	}
	namesOffset := r.index.offset + r.indexWidth*(int64(count)+1)
	names := bufio.NewReader(io.NewSectionReader(r.file, namesOffset, r.index.size-(namesOffset-r.index.offset)))
	entries := make(map[string][]int)
	for range count {
		offset, err := readIndexWord(reader, r.indexWidth)
		ordinal, ok := r.headers[offset]
		if err != nil || !ok {
			return fmt.Errorf("GNU symbol does not reference a native member")
		}
		if r.proof.members[ordinal].empty {
			return fmt.Errorf("GNU index references a native-empty member")
		}
		name, err := readName(names, 0)
		if err != nil || name == "" {
			return fmt.Errorf("invalid GNU symbol name")
		}
		entries[name] = append(entries[name], ordinal)
	}
	for {
		b, err := names.ReadByte()
		if err == io.EOF {
			break
		}
		if err != nil || b != 0 {
			return fmt.Errorf("invalid GNU symbol table padding")
		}
	}
	var sorted []string
	for name := range entries {
		sorted = append(sorted, name)
	}
	sort.Strings(sorted)
	hash := sha256.New()
	for _, name := range sorted {
		// Preserve resolution order for duplicate symbols, independently of
		// unrelated symbol ordering or GNU32/GNU64 table representation.
		fmt.Fprintf(hash, "%q:%v\n", name, entries[name])
	}
	copy(r.proof.index[:], hash.Sum(nil))
	return nil
}

func readIndexWord(reader io.Reader, width int64) (uint64, error) {
	if width == 4 {
		var value uint32
		err := binary.Read(reader, binary.BigEndian, &value)
		return uint64(value), err
	}
	var value uint64
	err := binary.Read(reader, binary.BigEndian, &value)
	return value, err
}

func compareArchives(before, after archiveProof) error {
	if after.metadata != 0 || len(before.members) != len(after.members) {
		return fmt.Errorf("native member count or metadata changed unexpectedly")
	}
	if before.index != after.index {
		return fmt.Errorf("GNU symbol index targets or duplicate resolution order changed")
	}
	for i, member := range before.members {
		if member != after.members[i] {
			var differences []string
			if member.name != after.members[i].name {
				differences = append(differences, "member name/order")
			}
			if member.empty != after.members[i].empty {
				differences = append(differences, "native-empty classification")
			}
			for j, label := range []string{"allocated sections", "external symbols", "native relocations"} {
				if member.components[j] != after.members[i].components[j] {
					differences = append(differences, label)
				}
			}
			if len(differences) == 0 {
				differences = append(differences, "combined native proof")
			}
			return fmt.Errorf("member %q changed: %s", member.name, strings.Join(differences, ", "))
		}
	}
	return nil
}
