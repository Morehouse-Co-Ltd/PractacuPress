package content

import (
	"strings"
	"unicode/utf8"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// BuildPreviewHTML truncates sanitized article HTML to a percentage of its plain
// text, stopping at a top-level block boundary.
//
// The first top-level block is always kept when percent > 0, so a short article
// still shows something rather than an empty box. The percentage is a text budget:
// a reader sees roughly that share of the characters the full body contains, not
// that share of the markup.
func BuildPreviewHTML(rendered string, percent int) string {
	rendered = strings.TrimSpace(rendered)
	if rendered == "" || percent <= 0 {
		return ""
	}
	if percent > MaxPreviewPercent {
		percent = MaxPreviewPercent
	}
	nodes, err := html.ParseFragment(strings.NewReader(rendered), &html.Node{
		Type:     html.ElementNode,
		Data:     "div",
		DataAtom: atom.Div,
	})
	if err != nil {
		// The sanitizer produced well formed HTML. If a legacy row is malformed,
		// falling back to an empty preview is safer than guessing at a cut.
		return ""
	}
	textTotal := 0
	for _, node := range nodes {
		textTotal += nodeTextRunes(node)
	}
	if textTotal == 0 {
		return ""
	}
	budget := percent * textTotal / 100
	if budget <= 0 {
		budget = 1
	}

	var builder strings.Builder
	used := 0
	for index, node := range nodes {
		count := nodeTextRunes(node)
		if index > 0 && used+count > budget {
			break
		}
		if err := html.Render(&builder, node); err != nil {
			return ""
		}
		used += count
	}
	return builder.String()
}

// nodeTextRunes counts the visible text of one node. Script and style nodes are
// skipped even though the sanitizer should have removed them.
func nodeTextRunes(node *html.Node) int {
	if node == nil {
		return 0
	}
	if node.Type == html.TextNode {
		return utf8.RuneCountInString(node.Data)
	}
	if node.Type == html.ElementNode && (node.Data == "script" || node.Data == "style") {
		return 0
	}
	total := 0
	for child := node.FirstChild; child != nil; child = child.NextSibling {
		total += nodeTextRunes(child)
	}
	return total
}
