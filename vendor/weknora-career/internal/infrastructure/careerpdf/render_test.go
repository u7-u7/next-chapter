package careerpdf

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/infrastructure/careerdocx"
	"github.com/stretchr/testify/require"
)

func TestRenderPDFChineseRoundTripAndPagination(t *testing.T) {
	d := careerdocx.Document{Blocks: []careerdocx.Block{{Paragraphs: []string{
		"合成测试资料，不是真实求职经历", "研发 <Agent> & RAG\t保留中文\n第二行",
		"https://example.invalid/plain-text 仅作普通文字；正文中的第 1 页需要保留。", strings.Repeat("分页验证中文 ABC 123。", 250),
	}}, {Paragraphs: []string{"末尾独立段落：不得丢失或更改批准顺序。"}}}}
	payload, err := Render(d)
	require.NoError(t, err)
	require.True(t, bytes.HasPrefix(payload, []byte("%PDF-")))
	require.LessOrEqual(t, len(payload), careerdocx.MaxOutputBytes)
	second, err := Render(d)
	require.NoError(t, err)
	require.Equal(t, payload, second)
	python := os.Getenv("CAREER_NATIVE_PYTHON")
	if python == "" {
		t.Skip("independent pypdf round-trip requires CAREER_NATIVE_PYTHON; acceptance verifier requires it")
	}
	expected := []string{careerdocx.Title, Notice}
	for _, block := range d.Blocks {
		expected = append(expected, block.Paragraphs...)
	}
	input, err := json.Marshal(map[string]any{"pdf": base64.StdEncoding.EncodeToString(payload), "expected": expected})
	require.NoError(t, err)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, python, "-c", `
import base64,io,json,re,sys
from pypdf import PdfReader
data=json.load(sys.stdin); r=PdfReader(io.BytesIO(base64.b64decode(data['pdf'])),strict=True)
assert 1 < len(r.pages) <= 100
assert not r.is_encrypted
assert not any(k in r.trailer['/Root'] for k in ('/OpenAction','/AA','/AcroForm'))
names=r.trailer['/Root'].get('/Names',{})
assert not names.get('/JavaScript')
assert not names.get('/EmbeddedFiles',{}).get('/Names')
text=''
for i,p in enumerate(r.pages,1):
 assert not p.get('/Annots')
 assert 594 < float(p.mediabox.width) < 596 and 841 < float(p.mediabox.height) < 843
 page=p.extract_text().rstrip(); footer='第 %d 页'%i
 assert page.endswith(footer)
 text+=page[:-len(footer)]
 fonts=p['/Resources']['/Font'].get_object()
 assert any('/ToUnicode' in f.get_object() and '/FontFile2' in f.get_object()['/DescendantFonts'][0].get_object()['/FontDescriptor'] for f in fonts.values())
normal=lambda s:re.sub(r'\s+','',s)
assert normal(text)==normal(''.join(data['expected'])), 'PDF round-trip lost/reordered approved characters'
print(json.dumps({'pages':len(r.pages),'round_trip':True,'embedded_font':True}))
`)
	cmd.Stdin = bytes.NewReader(input)
	result, err := cmd.CombinedOutput()
	require.NoError(t, err, string(result))
	t.Log(string(result))
}

func TestRenderPDFRejectsWithoutPartialBytes(t *testing.T) {
	for _, tc := range []struct {
		value string
		err   error
	}{
		{"", careerdocx.ErrInvalid}, {"invalid\x00", careerdocx.ErrInvalid}, {"first\r\nsecond", careerdocx.ErrLineEnding},
		{"emoji 😀", ErrUnsupportedGlyph}, {"supplementary CJK 𠀀", ErrUnsupportedGlyph},
		{strings.Repeat("a", careerdocx.MaxParagraphRunes+1), careerdocx.ErrLimit},
	} {
		payload, err := Render(careerdocx.Document{Blocks: []careerdocx.Block{{Paragraphs: []string{tc.value}}}})
		require.ErrorIs(t, err, tc.err)
		require.Nil(t, payload)
	}
	// The input fits the shared envelope but exceeds page capacity. Reject the
	// entire document instead of returning the first hundred pages as success.
	d := careerdocx.Document{Blocks: []careerdocx.Block{{Paragraphs: make([]string, careerdocx.MaxParagraphs)}}}
	for i := range d.Blocks[0].Paragraphs {
		d.Blocks[0].Paragraphs[i] = strings.Repeat("中", 1500)
	}
	require.NoError(t, careerdocx.Validate(d))
	payload, err := Render(d)
	require.ErrorIs(t, err, careerdocx.ErrLimit)
	require.Nil(t, payload)
	var out boundedOutput
	_, err = out.Write(make([]byte, careerdocx.MaxOutputBytes))
	require.NoError(t, err)
	_, err = out.Write([]byte("x"))
	require.ErrorIs(t, err, careerdocx.ErrLimit)
	require.Equal(t, careerdocx.MaxOutputBytes, out.Len())
}

func TestRenderPDFLegacyHeaderByteGolden(t *testing.T) {
	d := careerdocx.Document{Blocks: []careerdocx.Block{{Paragraphs: []string{"合成资料", " 既有中文 & <Agent>\t保留\n换行"}}}}
	body, e := Render(d)
	require.NoError(t, e)
	sum := sha256.Sum256(body)
	require.Equal(t, "ebfd026da27830fe138b82a4679275a20f1929f0d938f9930355e0b7db80d6a7", hex.EncodeToString(sum[:]), "empty mode must keep the measured pre-change artifact bytes")
}

func TestRenderPDFRewriteHeaderPreservesApprovedBody(t *testing.T) {
	d := careerdocx.Document{Mode: careerdocx.ModeRewrite, Blocks: []careerdocx.Block{{Paragraphs: []string{"用户批准的新措辞与角色边界", "保留原文第二段 ABC 123。\n下一行"}}}}
	body, e := Render(d)
	require.NoError(t, e)
	require.True(t, bytes.HasPrefix(body, []byte("%PDF-")))
	python := os.Getenv("CAREER_NATIVE_PYTHON")
	if python == "" {
		t.Skip("independent pypdf header/body round-trip requires CAREER_NATIVE_PYTHON")
	}
	expected := []string{careerdocx.RewriteTitle, careerdocx.RewriteNotice}
	for _, block := range d.Blocks {
		expected = append(expected, block.Paragraphs...)
	}
	input, e := json.Marshal(map[string]any{"pdf": base64.StdEncoding.EncodeToString(body), "expected": expected, "title": careerdocx.RewriteTitle + " - 新排版 PDF"})
	require.NoError(t, e)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, python, "-c", `import base64,io,json,re,sys
from pypdf import PdfReader
s=json.load(sys.stdin); r=PdfReader(io.BytesIO(base64.b64decode(s['pdf'])),strict=True)
assert r.metadata.title==s['title']
text=''
for i,p in enumerate(r.pages,1):
 v=p.extract_text().rstrip(); footer='第 %d 页'%i
 assert v.endswith(footer)
 text+=v[:-len(footer)]
normal=lambda v:re.sub(r'\s+','',v)
assert normal(text)==normal(''.join(s['expected'])), 'header or approved body differs'
print(json.dumps({'rewrite_header':True,'approved_body_preserved':True,'pages':len(r.pages)}))`)
	cmd.Stdin = bytes.NewReader(input)
	output, e := cmd.CombinedOutput()
	require.NoError(t, e, string(output))
	t.Log(string(output))
}
func TestRenderPDFRejectsUnknownMode(t *testing.T) {
	body, e := Render(careerdocx.Document{Mode: "untrusted", Blocks: []careerdocx.Block{{Paragraphs: []string{"unchanged approved text"}}}})
	require.ErrorIs(t, e, careerdocx.ErrInvalid)
	require.Nil(t, body)
}

func TestRenderPDFMixedTextWrappingPreservesSpacesAndPunctuation(t *testing.T) {
	value := "SYNTHETIC 01 | " + strings.Repeat("中文断行（保留全部批准字符），句号不落行首。", 40) +
		" English  double  spaces and PostgreSQL words.\n显式换行\t四格之后。" +
		strings.Repeat("English PostgreSQL words with punctuation. Master's team’s words. ", 40)
	body, err := Render(careerdocx.Document{Blocks: []careerdocx.Block{{Paragraphs: []string{value}}}})
	require.NoError(t, err)
	python := os.Getenv("CAREER_NATIVE_PYTHON")
	if python == "" {
		t.Skip("independent PDF layout checks require CAREER_NATIVE_PYTHON")
	}
	input, err := json.Marshal(map[string]string{"pdf": base64.StdEncoding.EncodeToString(body), "expected": value})
	require.NoError(t, err)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, python, "-c", `import base64,io,json,re,sys
from pypdf import PdfReader
s=json.load(sys.stdin); reader=PdfReader(io.BytesIO(base64.b64decode(s['pdf'])),strict=True); parts=[]
for page in reader.pages:
 page.extract_text(visitor_text=lambda text,cm,tm,font,size:parts.append(text) if size==11 else None)
text=''.join(parts)
assert text.replace('\n','')==s['expected'].replace('\t','    ').replace('\n',''), 'approved spaces or characters changed'
lines=[v.strip(' ') for v in text.splitlines() if v.strip(' ')]
assert lines[0].startswith('SYNTHETIC 01 | 中文'), 'mixed CJK line rewound to a distant ASCII space'
pattern="[A-Za-z]+(?:[’'][A-Za-z]+)*"
words=set(re.findall(pattern,s['expected']))
for line in lines:
 assert all(word in words for word in re.findall(pattern,line)), 'a short Latin word was split'
 assert line[0] not in '，。、；：？！）》〉】〕］｝”’,.;:!?%)]}', 'closing punctuation started a wrapped line: '+line
 assert line[-1] not in '（《〈【〔［｛“‘([{', 'opening punctuation ended a wrapped line: '+line
print(json.dumps({'pages':len(reader.pages),'spaces_exact':True,'punctuation_wraps':True}))`)
	cmd.Stdin = bytes.NewReader(input)
	result, err := cmd.CombinedOutput()
	require.NoError(t, err, string(result))
	t.Log(string(result))
}

func TestParagraphLineEndWordAndUnbreakableFallback(t *testing.T) {
	require.Equal(t, 2, paragraphLineEnd([]rune("中 team’s中"), 0, 7), "curly apostrophe must stay inside the short Latin word")
	require.Equal(t, 5, paragraphLineEnd([]rune("abcdefghijk"), 0, 5), "an overlong token must still advance")
	require.Equal(t, 5, paragraphLineEnd([]rune("）））））））"), 0, 5), "authored all-punctuation text cannot erase or stall")
}

func TestRenderPDFAvoidsSingleLineParagraphFragmentsAcrossPages(t *testing.T) {
	paragraphs := make([]string, 30)
	for i := range paragraphs {
		paragraphs[i] = fmt.Sprintf("P%02d ", i+1) + strings.Repeat("中文分页，保留整段批准内容。", 5+(i%4)*5)
		if i%3 == 0 {
			paragraphs[i] = fmt.Sprintf("P%02d A\n\nB\nC", i+1)
		}
	}
	paragraphs = append([]string{strings.Repeat("P91 filler\n", 36) + "P91 end", "P92 A\n\nB\nC"}, paragraphs...)
	body, err := Render(careerdocx.Document{Blocks: []careerdocx.Block{{Paragraphs: paragraphs}}})
	require.NoError(t, err)
	python := os.Getenv("CAREER_NATIVE_PYTHON")
	if python == "" {
		t.Skip("independent PDF page-fragment checks require CAREER_NATIVE_PYTHON")
	}
	input, err := json.Marshal(map[string]any{"pdf": base64.StdEncoding.EncodeToString(body), "expected": paragraphs})
	require.NoError(t, err)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, python, "-c", `import base64,io,json,re,sys
from pypdf import PdfReader
s=json.load(sys.stdin); reader=PdfReader(io.BytesIO(base64.b64decode(s['pdf'])),strict=True); all_text=''; current=None; segments={}
for number,page in enumerate(reader.pages):
 parts=[];page.extract_text(visitor_text=lambda text,cm,tm,font,size:parts.append(text) if size==11 else None)
 text=''.join(parts);all_text+=text
 for line in text.splitlines():
  if not line:continue
  match=re.match(r'P\d{2} ',line)
  if match:current=match.group(0)
  assert current is not None
  pages=segments.setdefault(current,{})
  pages[number]=pages.get(number,0)+1
assert all_text.replace('\n','')==''.join(s['expected']).replace('\n',''), 'pagination changed approved characters or spaces'
split=[pages for pages in segments.values() if len(pages)>1]
assert split, 'fixture must exercise a split paragraph'
assert all(min(pages.values())>=2 for pages in split), 'single-line orphan/widow paragraph fragment: '+str(split)
print(json.dumps({'pages':len(reader.pages),'split_paragraphs':len(split),'minimum_fragment_lines':min(min(v.values()) for v in split)}))`)
	cmd.Stdin = bytes.NewReader(input)
	result, err := cmd.CombinedOutput()
	require.NoError(t, err, string(result))
	t.Log(string(result))
}
