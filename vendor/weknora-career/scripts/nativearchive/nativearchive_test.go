package main

import (
	"bytes"
	"debug/elf"
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type fixture struct {
	metadata        bool
	metadataName    string
	metadataFlags   elf.SectionFlag
	code, data      []byte
	symbol          string
	functionValue   uint64
	functionSize    uint64
	objectSize      uint64
	addend          uint64
	machine         elf.Machine
	dataOnly        bool
	placeholder     bool
	undefined       bool
	forceReloc      bool
	localFunction   bool
	bss             bool
	ifunc           bool
	textFlags       elf.SectionFlag
	initArray       bool
	initEntsize     uint64
	initSize        int
	initAlign       uint64
	initOffset      uint64
	initType        uint32
	initSymbol      uint32
	initContent     byte
	initReversed    bool
	initSectionType elf.SectionType
}

func nativeFixture() fixture {
	return fixture{metadata: true, metadataName: ".llvmbc", code: []byte{0, 0, 0, 0x94, 0xc0, 3, 0x5f, 0xd6}, data: []byte{1, 2, 3, 4},
		symbol: "anydoc_test", functionSize: 8, objectSize: 4, machine: elf.EM_AARCH64}
}

type fixtureSection struct {
	name       string
	typ        elf.SectionType
	flags      elf.SectionFlag
	data       []byte
	link, info uint32
	entsize    uint64
	align      uint64
}

// These independent tiny ELF fixtures contain known ARM64 BL/RET instructions,
// four known data bytes, C ABI symbols and one native relocation. The positive
// output fixture omits metadata; it does not call the sanitizer to construct it.
func objectFixture(f fixture) []byte {
	sections := []fixtureSection{{}, {name: ".text", typ: elf.SHT_PROGBITS, flags: elf.SHF_ALLOC | elf.SHF_EXECINSTR, data: f.code},
		{name: ".data", typ: elf.SHT_PROGBITS, flags: elf.SHF_ALLOC | elf.SHF_WRITE, data: f.data}}
	if f.bss {
		sections[2].typ = elf.SHT_NOBITS
		sections[2].name = ".bss"
	}
	if f.textFlags != 0 {
		sections[1].flags = f.textFlags
	}
	if f.metadata {
		sections = append(sections, fixtureSection{name: f.metadataName, typ: elf.SHT_PROGBITS, flags: f.metadataFlags, data: []byte("BC\xc0\xdenative-test-metadata")},
			fixtureSection{name: ".llvmcmd", typ: elf.SHT_PROGBITS, data: []byte("rustc")})
	}
	initIndex := 0
	if f.initArray {
		initIndex = len(sections)
		contents := make([]byte, f.initSize)
		if len(contents) != 0 {
			contents[0] = f.initContent
		}
		kind := f.initSectionType
		if kind == elf.SHT_NULL {
			kind = elf.SHT_INIT_ARRAY
		}
		sections = append(sections, fixtureSection{name: ".init_array.00099", typ: kind, flags: elf.SHF_ALLOC | elf.SHF_WRITE,
			data: contents, entsize: f.initEntsize, align: f.initAlign})
	}
	strtab := []byte("\x00" + f.symbol + "\x00anydoc_table\x00native_dependency\x00")
	strtabIndex := uint32(len(sections))
	sections = append(sections, fixtureSection{name: ".strtab", typ: elf.SHT_STRTAB, data: strtab})
	symbols := make([]byte, 4*24)
	putSymbol(symbols[24:], 1, byte(elf.STB_GLOBAL)<<4|byte(elf.STT_FUNC), 1, f.functionValue, f.functionSize)
	if f.ifunc {
		symbols[28] = byte(elf.STB_GLOBAL)<<4 | byte(elf.STT_GNU_IFUNC)
	}
	putSymbol(symbols[48:], uint32(len(f.symbol)+2), byte(elf.STB_GLOBAL)<<4|byte(elf.STT_OBJECT), 2, 0, f.objectSize)
	putSymbol(symbols[72:], uint32(len(f.symbol)+2+len("anydoc_table")+1), byte(elf.STB_GLOBAL)<<4|byte(elf.STT_FUNC), 0, 0, 0)
	info := uint32(1)
	if f.dataOnly {
		symbols = append(make([]byte, 24), symbols[48:72]...)
	}
	if f.placeholder {
		symbols = make([]byte, 48)
		putSymbol(symbols[24:], 1, byte(elf.STB_LOCAL)<<4|byte(elf.STT_FILE), uint16(elf.SHN_ABS), 0, 0)
		info = 2
		if f.localFunction {
			entry := make([]byte, 24)
			putSymbol(entry, 1, byte(elf.STB_LOCAL)<<4|byte(elf.STT_FUNC), 1, 0, 0)
			symbols = append(symbols, entry...)
			info++
		}
		if f.undefined {
			entry := make([]byte, 24)
			putSymbol(entry, uint32(len(f.symbol)+2+len("anydoc_table")+1), byte(elf.STB_GLOBAL)<<4|byte(elf.STT_FUNC), 0, 0, 0)
			symbols = append(symbols, entry...)
		}
	}
	symtabIndex := uint32(len(sections))
	sections = append(sections, fixtureSection{name: ".symtab", typ: elf.SHT_SYMTAB, data: symbols, link: strtabIndex, info: info, entsize: 24})
	relocation := make([]byte, 24)
	binary.LittleEndian.PutUint64(relocation[8:], 3<<32|uint64(elf.R_AARCH64_CALL26))
	binary.LittleEndian.PutUint64(relocation[16:], f.addend)
	if (!f.placeholder && !f.dataOnly) || f.forceReloc {
		sections = append(sections, fixtureSection{name: ".rela.text", typ: elf.SHT_RELA, data: relocation, link: symtabIndex, info: 1, entsize: 24})
	}
	if f.initArray {
		relocations := make([]byte, 48)
		for i := 0; i < 2; i++ {
			ordinal := i
			if f.initReversed {
				ordinal = 1 - i
			}
			raw := relocations[i*24:]
			binary.LittleEndian.PutUint64(raw, uint64(ordinal)*8+f.initOffset)
			binary.LittleEndian.PutUint64(raw[8:], uint64(f.initSymbol)<<32|uint64(f.initType))
		}
		sections = append(sections, fixtureSection{name: ".rela.init_array.00099", typ: elf.SHT_RELA, data: relocations, link: symtabIndex, info: uint32(initIndex), entsize: 24})
	}
	shstrIndex := len(sections)
	sections = append(sections, fixtureSection{name: ".shstrtab", typ: elf.SHT_STRTAB})
	var names bytes.Buffer
	names.WriteByte(0)
	nameOffsets := make([]uint32, len(sections))
	for i := 1; i < len(sections); i++ {
		nameOffsets[i] = uint32(names.Len())
		names.WriteString(sections[i].name)
		names.WriteByte(0)
	}
	sections[shstrIndex].data = names.Bytes()
	image := make([]byte, 64)
	copy(image, []byte{0x7f, 'E', 'L', 'F', 2, 1, 1})
	binary.LittleEndian.PutUint16(image[16:], uint16(elf.ET_REL))
	binary.LittleEndian.PutUint16(image[18:], uint16(f.machine))
	binary.LittleEndian.PutUint32(image[20:], 1)
	binary.LittleEndian.PutUint16(image[52:], 64)
	binary.LittleEndian.PutUint16(image[58:], 64)
	binary.LittleEndian.PutUint16(image[60:], uint16(len(sections)))
	binary.LittleEndian.PutUint16(image[62:], uint16(shstrIndex))
	offsets := make([]uint64, len(sections))
	for i := 1; i < len(sections); i++ {
		image = append(image, make([]byte, (8-len(image)%8)%8)...)
		offsets[i] = uint64(len(image))
		image = append(image, sections[i].data...)
	}
	image = append(image, make([]byte, (8-len(image)%8)%8)...)
	binary.LittleEndian.PutUint64(image[40:], uint64(len(image)))
	for i, section := range sections {
		raw := make([]byte, 64)
		binary.LittleEndian.PutUint32(raw, nameOffsets[i])
		binary.LittleEndian.PutUint32(raw[4:], uint32(section.typ))
		binary.LittleEndian.PutUint64(raw[8:], uint64(section.flags))
		binary.LittleEndian.PutUint64(raw[24:], offsets[i])
		binary.LittleEndian.PutUint64(raw[32:], uint64(len(section.data)))
		binary.LittleEndian.PutUint32(raw[40:], section.link)
		binary.LittleEndian.PutUint32(raw[44:], section.info)
		align := section.align
		if align == 0 {
			align = 1
		}
		binary.LittleEndian.PutUint64(raw[48:], align)
		binary.LittleEndian.PutUint64(raw[56:], section.entsize)
		image = append(image, raw...)
	}
	return image
}

func putSymbol(raw []byte, name uint32, info byte, section uint16, value, size uint64) {
	binary.LittleEndian.PutUint32(raw, name)
	raw[4] = info
	binary.LittleEndian.PutUint16(raw[6:], section)
	binary.LittleEndian.PutUint64(raw[8:], value)
	binary.LittleEndian.PutUint64(raw[16:], size)
}

func appendMember(out []byte, name string, data []byte) []byte {
	header := fmt.Sprintf("%-16s%-12s%-6s%-6s%-8s%-10d`\n", name, "0", "0", "0", "644", len(data))
	out = append(out, header...)
	out = append(out, data...)
	if len(data)%2 != 0 {
		out = append(out, '\n')
	}
	return out
}

func archiveFixture(object []byte) []byte {
	return appendMember([]byte("!<arch>\n"), "native.o/", object)
}

func inspectFixture(t *testing.T, contents []byte, metadata bool) (archiveProof, error) {
	t.Helper()
	name := filepath.Join(t.TempDir(), "fixture.a")
	if err := os.WriteFile(name, contents, 0600); err != nil {
		t.Fatal(err)
	}
	return inspectArchive(name, elf.EM_AARCH64, metadata)
}

func TestMetadataRemovalPreservesNativeCodeDataSymbolsAndRelocations(t *testing.T) {
	f := nativeFixture()
	before, err := inspectFixture(t, archiveFixture(objectFixture(f)), true)
	if err != nil {
		t.Fatal(err)
	}
	f.metadata = false
	after, err := inspectFixture(t, archiveFixture(objectFixture(f)), false)
	if err != nil {
		t.Fatal(err)
	}
	if before.metadata != 2 || after.metadata != 0 || len(before.members) != 1 {
		t.Fatalf("unexpected proof counts: %+v / %+v", before, after)
	}
	if err := compareArchives(before, after); err != nil {
		t.Fatal(err)
	}
}

func TestUnsafeNativeInputsFailClosed(t *testing.T) {
	cases := map[string]func(*fixture){
		"wrong architecture":  func(f *fixture) { f.machine = elf.EM_X86_64 },
		"allocated metadata":  func(f *fixture) { f.metadataFlags = elf.SHF_ALLOC },
		"executable metadata": func(f *fixture) { f.metadataFlags = elf.SHF_EXECINSTR },
		"unknown LTO":         func(f *fixture) { f.metadataName = ".llvm.lto.hidden" },
		"function past code":  func(f *fixture) { f.functionValue = uint64(len(f.code)) },
		"function too large":  func(f *fixture) { f.functionSize = uint64(len(f.code) + 1) },
		"IR only ELF":         func(f *fixture) { f.code, f.data, f.functionSize, f.objectSize = nil, nil, 0, 0 },
	}
	for name, change := range cases {
		t.Run(name, func(t *testing.T) {
			f := nativeFixture()
			change(&f)
			if _, err := inspectFixture(t, archiveFixture(objectFixture(f)), true); err == nil {
				t.Fatal("unsafe object accepted")
			}
		})
	}
	for name, object := range map[string][]byte{"raw bitcode": {'B', 'C', 0xc0, 0xde}, "unknown object": []byte("unknown")} {
		t.Run(name, func(t *testing.T) {
			if _, err := inspectFixture(t, archiveFixture(object), true); err == nil {
				t.Fatal("non-native object accepted")
			}
		})
	}
}

func TestNativeMutationsAreRejected(t *testing.T) {
	f := nativeFixture()
	before, err := inspectFixture(t, archiveFixture(objectFixture(f)), true)
	if err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func(*fixture){
		"machine code":   func(f *fixture) { f.code[0] ^= 1 },
		"allocated data": func(f *fixture) { f.data[0] ^= 1 },
		"C ABI symbol":   func(f *fixture) { f.symbol = "anydoc_other" },
		"relocation":     func(f *fixture) { f.addend = 4 },
	} {
		t.Run(name, func(t *testing.T) {
			next := nativeFixture()
			next.metadata = false
			change(&next)
			after, err := inspectFixture(t, archiveFixture(objectFixture(next)), false)
			if err != nil {
				t.Fatal(err)
			}
			want := map[string]string{"machine code": "allocated sections", "allocated data": "allocated sections", "C ABI symbol": "external symbols", "relocation": "native relocations"}[name]
			if err := compareArchives(before, after); err == nil || !strings.Contains(err.Error(), want) {
				t.Fatalf("expected %s rejection, got %v", want, err)
			}
		})
	}
}

func TestArchiveFramingRejectsThinTruncatedAndInvalidNames(t *testing.T) {
	good := archiveFixture(objectFixture(nativeFixture()))
	for name, input := range map[string][]byte{
		"thin": []byte("!<thin>\n"), "truncated": good[:len(good)-1],
		"BSD name":           appendMember([]byte("!<arch>\n"), "#1/8", []byte("object.o")),
		"missing long table": appendMember([]byte("!<arch>\n"), "/0", objectFixture(nativeFixture())),
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := inspectFixture(t, input, true); err == nil {
				t.Fatal("invalid GNU archive accepted")
			}
		})
	}
}

func TestOutputCannotRetainLLVMMetadata(t *testing.T) {
	if _, err := inspectFixture(t, archiveFixture(objectFixture(nativeFixture())), false); err == nil || !strings.Contains(err.Error(), "metadata") {
		t.Fatalf("expected metadata rejection, got %v", err)
	}
}

func TestZeroSizedFunctionAliasStillRequiresNativeInstruction(t *testing.T) {
	f := nativeFixture()
	f.functionSize = 0
	if _, err := inspectFixture(t, archiveFixture(objectFixture(f)), true); err != nil {
		t.Fatal(err)
	}
	f.functionValue = uint64(len(f.code))
	if _, err := inspectFixture(t, archiveFixture(objectFixture(f)), true); err == nil {
		t.Fatal("one-past-code alias accepted")
	}
}

func emptyFixture() fixture {
	f := nativeFixture()
	f.code, f.data, f.functionSize, f.objectSize = nil, nil, 0, 0
	f.placeholder = true
	return f
}

func indexedArchive(object []byte, width int, symbol string, badOffset bool) []byte {
	payload := make([]byte, width*2)
	payload = append(payload, []byte(symbol)...)
	payload = append(payload, 0)
	offset := uint64(8 + 60 + len(payload) + len(payload)%2)
	if badOffset {
		offset++
	}
	name := "/"
	if width == 4 {
		binary.BigEndian.PutUint32(payload, 1)
		binary.BigEndian.PutUint32(payload[4:], uint32(offset))
	} else {
		name = "/SYM64/"
		binary.BigEndian.PutUint64(payload, 1)
		binary.BigEndian.PutUint64(payload[8:], offset)
	}
	return appendMember(appendMember([]byte("!<arch>\n"), name, payload), "native.o/", object)
}

func TestNativeEmptyZeroAXMemberIsPreservedWithoutIndexReferences(t *testing.T) {
	f := emptyFixture()
	before, err := inspectFixture(t, archiveFixture(objectFixture(f)), true)
	if err != nil {
		t.Fatal(err)
	}
	f.metadata = false
	after, err := inspectFixture(t, archiveFixture(objectFixture(f)), false)
	if err != nil {
		t.Fatal(err)
	}
	if before.empty != 1 || after.empty != 1 {
		t.Fatal("zero-runtime native ELF placeholder was not classified")
	}
	if err := compareArchives(before, after); err != nil {
		t.Fatal(err)
	}
	f.textFlags = elf.SHF_ALLOC
	changed, err := inspectFixture(t, archiveFixture(objectFixture(f)), false)
	if err != nil {
		t.Fatal(err)
	}
	if err := compareArchives(before, changed); err == nil {
		t.Fatal("zero-sized executable section header was silently changed")
	}
}

func TestNativeEmptyRejectsPayloadReferencesFunctionsAndIndexEntries(t *testing.T) {
	for name, change := range map[string]func(*fixture){
		"unbacked data":      func(f *fixture) { f.data = []byte{1} },
		"undefined external": func(f *fixture) { f.undefined = true },
		"local IR function":  func(f *fixture) { f.localFunction = true },
		"relocation":         func(f *fixture) { f.forceReloc = true },
	} {
		t.Run(name, func(t *testing.T) {
			f := emptyFixture()
			change(&f)
			if _, err := inspectFixture(t, archiveFixture(objectFixture(f)), true); err == nil {
				t.Fatal("unproven empty object accepted")
			}
		})
	}
	for _, width := range []int{4, 8} {
		t.Run(fmt.Sprint("index width ", width), func(t *testing.T) {
			if _, err := inspectFixture(t, indexedArchive(objectFixture(emptyFixture()), width, "hidden_function", false), true); err == nil {
				t.Fatal("index-referenced empty object accepted")
			}
		})
	}
	f := emptyFixture()
	f.code = []byte{0xc0, 3, 0x5f, 0xd6}
	proof, err := inspectFixture(t, archiveFixture(objectFixture(f)), true)
	if err != nil || proof.empty != 0 {
		t.Fatalf("native-code member must not be treated as empty: %+v %v", proof, err)
	}
}

func TestGNU32AndGNU64IndexesHaveEquivalentNativeTargets(t *testing.T) {
	f := nativeFixture()
	before, err := inspectFixture(t, indexedArchive(objectFixture(f), 4, f.symbol, false), true)
	if err != nil {
		t.Fatal(err)
	}
	f.metadata = false
	after, err := inspectFixture(t, indexedArchive(objectFixture(f), 8, f.symbol, false), false)
	if err != nil {
		t.Fatal(err)
	}
	if err := compareArchives(before, after); err != nil {
		t.Fatal(err)
	}
	changed, err := inspectFixture(t, indexedArchive(objectFixture(f), 8, "other_function", false), false)
	if err != nil {
		t.Fatal(err)
	}
	if err := compareArchives(before, changed); err == nil {
		t.Fatal("changed archive symbol resolution accepted")
	}
	for _, width := range []int{4, 8} {
		if _, err := inspectFixture(t, indexedArchive(objectFixture(f), width, f.symbol, true), false); err == nil {
			t.Fatal("index into the middle of an object accepted")
		}
	}
}

func TestNativeDataAndBSSObjectsKeepTheirDefinitionAndZeroSemantics(t *testing.T) {
	for _, bss := range []bool{false, true} {
		t.Run(fmt.Sprint("bss=", bss), func(t *testing.T) {
			f := nativeFixture()
			f.code, f.dataOnly, f.bss = nil, true, bss
			before, err := inspectFixture(t, archiveFixture(objectFixture(f)), true)
			if err != nil {
				t.Fatal(err)
			}
			f.metadata = false
			if bss {
				// NOBITS has zero semantics; its incidental file offset/bytes
				// must never be mistaken for its runtime contents.
				f.data = []byte{9, 9, 9, 9}
			}
			after, err := inspectFixture(t, archiveFixture(objectFixture(f)), false)
			if err != nil {
				t.Fatal(err)
			}
			if err := compareArchives(before, after); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestIFuncRequiresBoundedExecutableNativeImplementation(t *testing.T) {
	f := nativeFixture()
	f.ifunc = true
	if _, err := inspectFixture(t, archiveFixture(objectFixture(f)), true); err != nil {
		t.Fatal(err)
	}
	f.functionSize = uint64(len(f.code) + 1)
	if _, err := inspectFixture(t, archiveFixture(objectFixture(f)), true); err == nil {
		t.Fatal("out-of-range IFUNC implementation accepted")
	}
}

func TestInputOutputAliasesCannotReplaceCargoArchive(t *testing.T) {
	dir := t.TempDir()
	input, output := filepath.Join(dir, "cargo.a"), filepath.Join(dir, "alias.a")
	data := archiveFixture(objectFixture(nativeFixture()))
	if err := os.WriteFile(input, data, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(input, output); err != nil {
		t.Fatal(err)
	}
	if err := sanitize(input, output, "aarch64-unknown-linux-gnu"); err == nil {
		t.Fatal("Cargo archive alias accepted")
	}
	actual, err := os.ReadFile(input)
	if err != nil || !bytes.Equal(actual, data) {
		t.Fatal("Cargo input changed")
	}
}

func TestRepeatedELFNamesAreBoundedBeforeParserAllocation(t *testing.T) {
	budget := nameBudget{data: append(bytes.Repeat([]byte{'a'}, 1024), 0), seen: make(map[uint32]int)}
	for i := 0; i < maxStructuralBytes/1024; i++ {
		if err := budget.add(0); err != nil {
			t.Fatal(err)
		}
	}
	if err := budget.add(0); err == nil {
		t.Fatal("unbounded repeated-name allocations accepted")
	}
}

func constructorFixture() fixture {
	f := nativeFixture()
	f.initArray, f.initSize, f.initAlign = true, 16, 8
	f.initType, f.initSymbol = uint32(elf.R_AARCH64_ABS64), 1
	return f
}

func TestELF64InitializerImplicitAndExplicitPointerWidthsAreEquivalent(t *testing.T) {
	f := constructorFixture()
	before, err := inspectFixture(t, archiveFixture(objectFixture(f)), true)
	if err != nil {
		t.Fatal(err)
	}
	f.metadata, f.initEntsize = false, 8
	after, err := inspectFixture(t, archiveFixture(objectFixture(f)), false)
	if err != nil {
		t.Fatal(err)
	}
	if err := compareArchives(before, after); err != nil {
		t.Fatal(err)
	}
}

func TestInitializerLayoutAndRuntimeDifferencesAreNotIgnored(t *testing.T) {
	f := constructorFixture()
	before, err := inspectFixture(t, archiveFixture(objectFixture(f)), true)
	if err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func(*fixture){
		"four-byte entry":           func(f *fixture) { f.initEntsize = 4 },
		"sixteen-byte entry":        func(f *fixture) { f.initEntsize = 16 },
		"partial pointer":           func(f *fixture) { f.initSize = 15 },
		"bad alignment":             func(f *fixture) { f.initAlign = 4 },
		"different valid alignment": func(f *fixture) { f.initAlign = 16 },
		"native content":            func(f *fixture) { f.initContent = 1 },
		"relocation offset":         func(f *fixture) { f.initOffset = 8 },
		"relocation type":           func(f *fixture) { f.initType = uint32(elf.R_AARCH64_ABS32) },
		"relocation symbol":         func(f *fixture) { f.initSymbol = 3 },
		"relocation order":          func(f *fixture) { f.initReversed = true },
	} {
		t.Run(name, func(t *testing.T) {
			next := constructorFixture()
			next.metadata, next.initEntsize = false, 8
			change(&next)
			after, err := inspectFixture(t, archiveFixture(objectFixture(next)), false)
			if err == nil && compareArchives(before, after) == nil {
				t.Fatal("initializer runtime/layout mutation accepted")
			}
		})
	}
}

func TestOtherArrayTypesDoNotInheritInitializerCanonicalization(t *testing.T) {
	for _, kind := range []elf.SectionType{elf.SHT_FINI_ARRAY, elf.SHT_PREINIT_ARRAY} {
		t.Run(kind.String(), func(t *testing.T) {
			f := constructorFixture()
			f.initSectionType = kind
			before, err := inspectFixture(t, archiveFixture(objectFixture(f)), true)
			if err != nil {
				t.Fatal(err)
			}
			f.metadata, f.initEntsize = false, 8
			after, err := inspectFixture(t, archiveFixture(objectFixture(f)), false)
			if err != nil {
				t.Fatal(err)
			}
			if err := compareArchives(before, after); err == nil {
				t.Fatal("unobserved array type was canonicalized")
			}
		})
	}
}
