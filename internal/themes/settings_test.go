package themes

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestSettingsRejectJavascriptURLs(t *testing.T) {
	source := `<html><body><a data-pp-setting="home.link" data-pp-setting-attr="href" href="/safe">x</a></body></html>`
	design := testDesign(map[string]map[string]any{
		"home": {"link": "javascript:alert(1)"},
	})
	html, err := Render(RenderInput{
		Source: []byte(source),
		Theme:  testInstalledTheme(),
		Page:   PageRef{Kind: PageKindHome, URL: "/"},
		Site:   SiteInfo{ID: "s1", Name: "Practacu"},
		Design: design,
	})
	require.NoError(t, err)
	body := string(html)
	require.Contains(t, body, `href="/safe"`)
	require.NotContains(t, body, `href="javascript:`)
}

func TestSettingsHiddenToggle(t *testing.T) {
	source := `<html><body><div data-pp-setting="home.promo" data-pp-setting-attr="hidden">promo</div></body></html>`
	design := testDesign(map[string]map[string]any{"home": {"promo": true}})
	html, err := Render(RenderInput{
		Source: []byte(source),
		Theme:  testInstalledTheme(),
		Page:   PageRef{Kind: PageKindHome, URL: "/"},
		Site:   SiteInfo{ID: "s1", Name: "Practacu"},
		Design: design,
	})
	require.NoError(t, err)
	require.Contains(t, string(html), `hidden=""`)

	design.Settings["home"]["promo"] = false
	html, err = Render(RenderInput{
		Source: []byte(source),
		Theme:  testInstalledTheme(),
		Page:   PageRef{Kind: PageKindHome, URL: "/"},
		Site:   SiteInfo{ID: "s1", Name: "Practacu"},
		Design: design,
	})
	require.NoError(t, err)
	require.False(t, strings.Contains(string(html), "hidden="))
}
