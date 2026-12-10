package themes

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func testInstalledTheme() InstalledTheme {
	return InstalledTheme{
		Manifest: Manifest{
			ID:           "aurora",
			Name:         "Aurora",
			PrimaryColor: "#7aa2ff",
		},
	}
}

func testDesign(settings map[string]map[string]any) Design {
	return Design{
		Language: "zh-CN",
		SEO:      SEO{Indexable: true},
		Settings: settings,
		Chrome: Chrome{
			BrandName:    "Practacu",
			BrandSub:     "Independent publishing",
			Announcement: "新刊上线",
			Nav: []NavItem{
				{Label: "首页", Href: "/"},
				{Label: "关于", Href: "/about", Children: []NavItem{{Label: "团队", Href: "/about/team"}}},
			},
			FooterColumns: []FooterColumn{{
				Title: "栏目",
				Links: []FooterLink{{Label: "文章", Href: "/articles"}},
			}},
			FooterText: "© {year} {site}",
			ShowFiling: true,
			ICP:        "京ICP备00000000号",
		},
	}
}

const testPage = `<!doctype html>
<html><head><title>旧标题</title></head>
<body>
<nav data-pp-zone="nav"></nav>
<div data-pp-zone="announce"></div>
<main>
  <h1 data-pp-zone="title">占位标题</h1>
  <div data-pp-zone="meta"></div>
  <article data-pp-zone="content"></article>
  <h2 data-pp-setting="home.eyebrow">默认眉题</h2>
  <a data-pp-setting="home.link" data-pp-setting-attr="href" href="/old">链接</a>
  <div class="promo" data-pp-setting="home.promo_on" data-pp-setting-attr="hidden">促销</div>
</main>
<footer data-pp-zone="footer"></footer>
</body></html>`

func TestRenderInjectsChromeArticleAndMetadata(t *testing.T) {
	article := Article{
		ID:           "c1",
		Slug:         "hello",
		Title:        "你好，世界",
		Summary:      "摘要一句话",
		RenderedHTML: `<p>正文<strong>加粗</strong></p>`,
		AuthorName:   "作者",
		PublishedAt:  time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC),
		Tags:         []string{"随笔"},
	}
	html, err := Render(RenderInput{
		Source:  []byte(testPage),
		Theme:   testInstalledTheme(),
		Page:    PageRef{Kind: PageKindArticle, Key: "article", Title: "你好，世界", URL: "/a/hello"},
		Site:    SiteInfo{ID: "s1", Name: "Practacu", Description: "站点简介", Origin: "https://example.com"},
		Design:  testDesign(map[string]map[string]any{"home": {"eyebrow": "极光", "link": "/new", "promo_on": true}}),
		Article: &article,
		Now:     time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC),
	})
	require.NoError(t, err)
	body := string(html)

	require.Contains(t, body, `<title>你好，世界 · Practacu</title>`)
	require.Contains(t, body, "你好，世界")
	require.Contains(t, body, `<p>正文<strong>加粗</strong></p>`)
	require.Contains(t, body, `class="pp-nav"`)
	require.Contains(t, body, `href="/about"`)
	require.Contains(t, body, `class="pp-footer"`)
	require.Contains(t, body, "© 2026 Practacu")
	require.Contains(t, body, "京ICP备00000000号")
	require.Contains(t, body, "新刊上线")
	require.Contains(t, body, `rel="canonical" href="https://example.com/a/hello"`)
	require.Contains(t, body, `property="og:title"`)
	require.Contains(t, body, `name="description" content="摘要一句话"`)
	require.Contains(t, body, `--pp-primary:#7aa2ff`)
	require.Contains(t, body, `/theme-runtime/base.css`)
	require.Contains(t, body, `id="pp-theme-boot"`)
	require.Contains(t, body, `"kind":"article"`)
	require.NotContains(t, body, "旧标题")

	// Settings replace defaults and attributes; a truthy boolean hides the node.
	require.Contains(t, body, "极光")
	require.Contains(t, body, `href="/new"`)
	require.Contains(t, body, `class="promo" data-pp-setting="home.promo_on" data-pp-setting-attr="hidden" hidden=""`)
	require.NotContains(t, body, "默认眉题")
}

func TestRenderKeepsThemeWrittenChrome(t *testing.T) {
	source := `<html><body><nav data-pp-zone="nav"><a href="/custom">自定义</a></nav></body></html>`
	html, err := Render(RenderInput{
		Source: []byte(source),
		Theme:  testInstalledTheme(),
		Page:   PageRef{Kind: PageKindHome, URL: "/"},
		Site:   SiteInfo{ID: "s1", Name: "Practacu"},
		Design: testDesign(nil),
	})
	require.NoError(t, err)
	require.Contains(t, string(html), "自定义")
	require.NotContains(t, string(html), "pp-nav", "a non-empty zone must not be overwritten")
}

func TestRenderBootDataCannotBreakOutOfScript(t *testing.T) {
	source := `<html><body><div data-pp-zone="content"></div></body></html>`
	article := Article{ID: "c1", Title: `</script><script>alert(1)</script>`, RenderedHTML: "<p>x</p>"}
	html, err := Render(RenderInput{
		Source:  []byte(source),
		Theme:   testInstalledTheme(),
		Page:    PageRef{Kind: PageKindArticle, URL: "/a/x"},
		Site:    SiteInfo{ID: "s1", Name: "Practacu"},
		Design:  testDesign(nil),
		Article: &article,
	})
	require.NoError(t, err)
	text := string(html)
	require.NotContains(t, text, `</script><script>alert(1)</script>`)
	require.Contains(t, text, `\u003c/script\u003e`)
}

func TestRenderInjectsEditorFrame(t *testing.T) {
	source := `<html><body><div data-pp-zone="editor"></div></body></html>`
	html, err := Render(RenderInput{
		Source:    []byte(source),
		Theme:     testInstalledTheme(),
		Page:      PageRef{Kind: PageKindArticleEdit, URL: "/write/article/c1"},
		Site:      SiteInfo{ID: "s1", Name: "Practacu"},
		Design:    testDesign(nil),
		EditorURL: "/write/article/c1?pp_embed=1",
	})
	require.NoError(t, err)
	require.Contains(t, string(html), `src="/write/article/c1?pp_embed=1"`)
	require.Contains(t, string(html), `pp-editor-frame`)
}

func TestParseDesignAppliesDefaultsAndThemeSettings(t *testing.T) {
	document, err := json.Marshal(map[string]any{
		"language": "en",
		"layout": map[string]any{
			"show_articles": true,
			"show_search":   true,
			"footer_columns": []any{
				map[string]any{"title": "Links", "links": []any{
					map[string]any{"label": "Home", "href": "/"},
					map[string]any{"label": "Bad", "href": "javascript:alert(1)"},
				}},
			},
			"announcement": "Hello",
		},
		"pages": []any{
			map[string]any{"id": "p1", "slug": "about", "title": "About", "status": "published", "show_in_nav": true},
		},
		"extensions": map[string]any{"announcement": false},
		"theme_settings": map[string]any{
			"aurora": map[string]any{"home": map[string]any{"eyebrow": "Aurora"}},
		},
	})
	require.NoError(t, err)

	design := ParseDesign(document, SiteInfo{ID: "s1", Name: "Site", Description: "Desc"}, "aurora")
	require.Equal(t, "en", design.Language)
	require.Equal(t, "", design.Chrome.Announcement, "the announcement switch must win")
	require.Equal(t, "Home", design.Chrome.Nav[0].Label)
	require.Len(t, design.Chrome.Nav, 4, "home + about + articles + search")
	require.Equal(t, "About", design.Chrome.Nav[1].Label)
	require.Len(t, design.Chrome.FooterColumns[0].Links, 2)
	require.Equal(t, "/", design.Chrome.FooterColumns[0].Links[0].Href)
	require.Empty(t, design.Chrome.FooterColumns[0].Links[1].Href, "an unsafe href keeps the label but loses the link")

	value, ok := design.Setting("home", "eyebrow")
	require.True(t, ok)
	require.Equal(t, "Aurora", value)

	empty := ParseDesign(nil, SiteInfo{ID: "s1", Name: "Site"}, "aurora")
	require.Equal(t, "zh-CN", empty.Language)
	require.True(t, empty.SEO.Indexable)
	require.Equal(t, "首页", empty.Chrome.Nav[0].Label)
}

func TestSafeHref(t *testing.T) {
	for _, value := range []string{"/about", "https://example.com", "mailto:a@b.c", "tel:123", "#top"} {
		require.Equal(t, value, SafeHref(value), value)
	}
	for _, value := range []string{"", "javascript:alert(1)", "//evil.example", "data:text/html,x", "ftp://x"} {
		require.Empty(t, SafeHref(value), value)
	}
}

func TestSettingValue(t *testing.T) {
	require.Equal(t, "hello", SettingValue("hello"))
	require.Equal(t, "true", SettingValue(true))
	require.Equal(t, "12.5", SettingValue(12.5))
}
