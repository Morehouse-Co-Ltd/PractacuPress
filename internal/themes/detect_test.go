package themes

import (
	"encoding/json"
	"strings"
	"testing"

	xhtml "golang.org/x/net/html"

	"github.com/stretchr/testify/require"
)

const markedPage = `<!doctype html><html><head><title>x</title></head><body>
<nav data-pp-zone="nav"></nav>
<main>
  <section data-pp-component="hero" data-pp-id="hero" data-pp-name="开屏">
    <h1 data-pp-field="title" data-pp-label="主标题">把光留在页面上</h1>
    <p data-pp-field="subtitle">极光专题</p>
    <a data-pp-field="cta" data-pp-field-type="url" href="/archive">开始阅读</a>
    <img data-pp-field="cover" data-pp-field-type="image" src="/themes/aurora/a.jpg" alt="">
  </section>
  <section data-pp-component="features" data-pp-id="features">
    <h2 data-pp-field="title">功能</h2>
  </section>
</main>
<div data-pp-zone="content"></div>
</body></html>`

const semanticPage = `<!doctype html><html><body>
<main>
  <section><h2>关于本站</h2><p>一段介绍文字。</p><a href="/about">了解更多</a></section>
</main>
</body></html>`

func TestInspectDetectsMarkedComponents(t *testing.T) {
	inspection := Inspect([]byte(markedPage), "aurora", "home")
	require.True(t, inspection.Supported)
	require.NotEmpty(t, inspection.SourceHash)
	require.Equal(t, []string{"nav", "content"}, inspection.Zones)
	require.Len(t, inspection.Components, 2)

	hero := inspection.Components[0]
	require.Equal(t, "hero", hero.ID)
	require.Equal(t, "开屏", hero.Name)
	require.Len(t, hero.Fields, 4)
	require.Equal(t, "title", hero.Fields[0].Key)
	require.Equal(t, "把光留在页面上", hero.Fields[0].Value)
	require.Equal(t, "url", hero.Fields[2].Type)
	require.Equal(t, "/archive", hero.Fields[2].Value)
	require.Equal(t, "cover", hero.Fields[3].Key)
	require.Equal(t, "src", hero.Fields[3].Attr)
}

func TestInspectFallsBackToSemanticSections(t *testing.T) {
	inspection := Inspect([]byte(semanticPage), "aurora", "template:about")
	require.True(t, inspection.Supported)
	require.NotEmpty(t, inspection.Components)
	fields := inspection.Components[0].Fields
	require.NotEmpty(t, fields)
	require.True(t, strings.HasPrefix(fields[0].Target, "path:"))
}

func TestInspectReportsUnsupportedMarkup(t *testing.T) {
	inspection := Inspect([]byte(`<html><body></body></html>`), "aurora", "home")
	require.False(t, inspection.Supported)
	require.Equal(t, InspectionNoComponents, inspection.Reason)

	empty := Inspect(nil, "aurora", "home")
	require.False(t, empty.Supported)
	require.Equal(t, InspectionNoHTMLPage, empty.Reason)
}

func TestApplyEditsMutatesTargets(t *testing.T) {
	document, err := xhtml.Parse(strings.NewReader(markedPage))
	require.NoError(t, err)

	inserted := `<section data-pp-component="pricing"><h2 data-pp-field="title">价格</h2></section>`
	ApplyEdits(document, []EditOp{
		{Op: OpSetText, Target: "path:7", Value: "新的主标题"},
		{Op: OpSetAttr, Target: "path:9", Attr: "href", Value: "/start"},
		{Op: OpHide, Target: "id:features"},
		{Op: OpInsert, Component: "pricing", Zone: "content"},
	}, func(id string) (string, bool) {
		if id == "pricing" {
			return inserted, true
		}
		return "", false
	})

	var out strings.Builder
	require.NoError(t, xhtml.Render(&out, document))
	body := out.String()
	require.Contains(t, body, "新的主标题")
	require.Contains(t, body, `href="/start"`)
	require.Contains(t, body, `hidden=""`)
	require.Contains(t, body, `data-pp-component="pricing"`)
	require.NotContains(t, body, "把光留在页面上")
}

func TestEditsForReadsOnePage(t *testing.T) {
	raw, err := json.Marshal(map[string]any{
		"home": map[string]any{
			"version": 1,
			"ops":     []any{map[string]any{"op": "set_text", "target": "id:hero", "value": "x"}},
		},
	})
	require.NoError(t, err)
	ops := EditsFor(raw, "home")
	require.Len(t, ops, 1)
	require.Empty(t, EditsFor(raw, "article"))
	require.Empty(t, EditsFor(nil, "home"))
	require.Empty(t, EditsFor([]byte("not json"), "home"))
}

func TestPageFileForResolvesPageKeys(t *testing.T) {
	theme := InstalledTheme{
		Manifest: Manifest{
			ID:    "aurora",
			Pages: Pages{Home: "index.html", Article: "article.html"},
		},
		Capabilities: Capabilities{
			Home:          true,
			Article:       true,
			PageTemplates: []string{"about"},
			ExtraPages:    []ExtraPage{{ID: "archive", Path: "/articles", File: "archive.html"}},
		},
	}
	design := Design{Pages: []DesignPage{{ID: "p1", Slug: "about", ThemeTemplate: "about"}}}

	file, ok := PageFileFor(theme, "home", design)
	require.True(t, ok)
	require.Equal(t, "assets/html/index.html", file)
	file, ok = PageFileFor(theme, "page:p1", design)
	require.True(t, ok)
	require.Equal(t, "assets/html/page/about.html", file)
	file, ok = PageFileFor(theme, "extra:archive", design)
	require.True(t, ok)
	require.Equal(t, "assets/html/archive.html", file)
	_, ok = PageFileFor(theme, "article_edit", design)
	require.False(t, ok)
	_, ok = PageFileFor(theme, "unknown", design)
	require.False(t, ok)
}
