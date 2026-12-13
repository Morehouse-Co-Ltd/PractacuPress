package content

import (
	"strings"
	"testing"
)

func TestBuildPreviewHTMLKeepsWholeBlocks(t *testing.T) {
	html := `<p>one two three</p><p>four five six</p><p>seven eight nine</p>`
	preview := BuildPreviewHTML(html, 40)
	if !strings.Contains(preview, "one two three") {
		t.Fatalf("preview lost the first block: %q", preview)
	}
	if strings.Contains(preview, "seven eight nine") {
		t.Fatalf("preview leaked the last block: %q", preview)
	}
	if strings.Count(preview, "<p>") != strings.Count(preview, "</p>") {
		t.Fatalf("preview is not balanced: %q", preview)
	}
}

func TestBuildPreviewHTMLHandlesCJKAndVoidTags(t *testing.T) {
	html := `<p>第一段文字很长</p><p>第二段<img src="/x.png" alt="">文字</p><p>第三段</p>`
	preview := BuildPreviewHTML(html, 50)
	if !strings.Contains(preview, "第一段文字很长") {
		t.Fatalf("preview lost CJK text: %q", preview)
	}
	if strings.Contains(preview, "第三段") {
		t.Fatalf("preview kept a block past the budget: %q", preview)
	}
}

func TestBuildPreviewHTMLZeroAndEmpty(t *testing.T) {
	if got := BuildPreviewHTML("<p>body</p>", 0); got != "" {
		t.Fatalf("zero percent preview = %q, want empty", got)
	}
	if got := BuildPreviewHTML("", 50); got != "" {
		t.Fatalf("empty body preview = %q, want empty", got)
	}
}

func TestAttachmentIDRoundTrip(t *testing.T) {
	ids := []string{"11111111-1111-1111-1111-111111111111", "22222222-2222-2222-2222-222222222222"}
	encoded := EncodeAttachmentIDs(ids)
	got := DecodeAttachmentIDs(encoded)
	if len(got) != 2 || got[0] != ids[0] || got[1] != ids[1] {
		t.Fatalf("round trip = %#v, want %#v", got, ids)
	}
	if DecodeAttachmentIDs("not json") != nil {
		t.Fatal("malformed attachment list should decode to nil")
	}
}
