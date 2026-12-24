package ginrouter

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"github.com/practacu/practacu-press/internal/content"
	"github.com/practacu/practacu-press/internal/platform/config"
	apperr "github.com/practacu/practacu-press/internal/platform/errors"
	"github.com/practacu/practacu-press/internal/site"
	"github.com/practacu/practacu-press/internal/themes"
	"github.com/practacu/practacu-press/internal/transport/http/gin/middleware"
)

type stubThemeStore struct {
	themes map[string]themes.InstalledTheme
	files  map[string]map[string][]byte
	roots  map[string]string
}

func (s *stubThemeStore) Get(id string) (themes.InstalledTheme, bool) {
	value, ok := s.themes[id]
	return value, ok
}

func (s *stubThemeStore) ReadFile(id, relative string) ([]byte, error) {
	files, ok := s.files[id]
	if !ok {
		return nil, os.ErrNotExist
	}
	data, ok := files[relative]
	if !ok {
		return nil, os.ErrNotExist
	}
	return data, nil
}

func (s *stubThemeStore) Resolve(id, relative string) (string, error) {
	root, ok := s.roots[id]
	if !ok {
		return "", os.ErrNotExist
	}
	if strings.Contains(relative, "..") || strings.HasPrefix(relative, "/") {
		return "", os.ErrPermission
	}
	target := filepath.Join(root, filepath.FromSlash(relative))
	if !strings.HasPrefix(filepath.Clean(target), filepath.Clean(root)+string(filepath.Separator)) {
		return "", os.ErrPermission
	}
	return target, nil
}

type stubThemeContent struct {
	items map[string]content.Content
}

func (s *stubThemeContent) LocateAddress(
	_ context.Context,
	_ string,
	kind, key string,
) (string, string, string, string, string, string, string, time.Time, time.Time, bool, error) {
	if kind != string(content.KindArticle) && kind != string(content.KindPost) {
		return "", "", "", "", "", "", "", time.Time{}, time.Time{}, false, nil
	}
	for id, item := range s.items {
		if item.Slug == key || id == key {
			published := time.Time{}
			if item.PublishedAt != nil {
				published = *item.PublishedAt
			}
			return id, item.Slug, item.Title, item.CategoryID, item.AuthorID, item.PublicID, item.NumericID, published, item.CreatedAt, true, nil
		}
	}
	return "", "", "", "", "", "", "", time.Time{}, time.Time{}, false, nil
}

func (s *stubThemeContent) Get(_ context.Context, _ content.Actor, contentID string) (content.Content, error) {
	item, ok := s.items[contentID]
	if !ok {
		return content.Content{}, content.ErrNotFound
	}
	if item.AccessMode == content.AccessMembers {
		return content.Content{}, content.ErrMembersOnly
	}
	return item, nil
}

type stubThemeAuthors struct{}

func (stubThemeAuthors) Membership(context.Context, string, string) (site.Member, error) {
	return site.Member{DisplayName: "作者甲"}, nil
}

type stubIPPolicy struct {
	allowed bool
	err     error
	calls   *int
}

func (s stubIPPolicy) AllowsIP(context.Context, string, string) (bool, error) {
	if s.calls != nil {
		*s.calls++
	}
	return s.allowed, s.err
}

const homePageHTML = `<!doctype html><html><head><title>旧标题</title></head><body>
<nav data-pp-zone="nav"></nav>
<main><h1 data-pp-zone="title">占位</h1><div data-pp-zone="content"></div></main>
<footer data-pp-zone="footer"></footer>
</body></html>`

const articlePageHTML = `<!doctype html><html><head><title>文章</title></head><body>
<main><h1 data-pp-zone="title"></h1><div data-pp-zone="meta"></div><article data-pp-zone="content"></article></main>
</body></html>`

// spaIndexHTML is the frontend the fallback tests expect to answer. The
// repository tracks no web build (only a placeholder), so CI has no embedded
// frontend: a test that asserts the SPA answered has to wire this fixture
// instead of passing locally against a machine that ran `npm run build`.
const spaIndexHTML = `<!doctype html><html><body><div id="spa-root"></div></body></html>`

func themeSpa() fstest.MapFS {
	return fstest.MapFS{"index.html": &fstest.MapFile{Data: []byte(spaIndexHTML)}}
}

func themeFixture(t *testing.T, extraFile string) (*stubThemeStore, []byte, *stubThemeContent) {
	t.Helper()
	root := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(root, "assets", "html"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(root, "assets", "html", "index.html"), []byte(homePageHTML), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(root, "assets", "html", "article.html"), []byte(articlePageHTML), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(root, "assets", "html", "style.css"), []byte("body{color:red}"), 0o644))

	store := &stubThemeStore{
		themes: map[string]themes.InstalledTheme{
			"aurora": {
				Manifest: themes.Manifest{
					ID: "aurora", Name: "Aurora", PrimaryColor: "#7aa2ff",
				},
				Capabilities: themes.Capabilities{Home: true, Article: true},
			},
		},
		files: map[string]map[string][]byte{
			"aurora": {
				"assets/html/index.html":   []byte(homePageHTML),
				"assets/html/article.html": []byte(articlePageHTML),
			},
		},
		roots: map[string]string{"aurora": root},
	}
	published := time.Date(2026, 2, 3, 4, 5, 6, 0, time.UTC)
	contentStore := &stubThemeContent{items: map[string]content.Content{
		"c1": {
			ID: "c1", SiteID: "site_1", AuthorID: "u1", Kind: content.KindArticle,
			Status: content.StatusPublished, Title: "你好，世界", Slug: "hello",
			Summary: "摘要", RenderedHTML: "<p>正文内容</p>", Tags: []string{"随笔"},
			PublishedAt: &published, CreatedAt: published,
		},
	}}
	document := []byte(`{"active_theme":"aurora","layout":{"nav_tabs":[{"label":"首页","href":"/"}]},"seo":{"indexable":true}}`)
	return store, document, contentStore
}

func themePagesRouter(t *testing.T, store *stubThemeStore, document []byte, contentStore *stubThemeContent, ip middlewareIP) *gin.Engine {
	t.Helper()
	resolved := site.Site{ID: "site_1", Name: "Practacu", Description: "站点简介", VisibilityMode: site.VisibilityPublic}
	return testRouter(t, Dependencies{
		Config:       config.Config{AppEnv: config.EnvTest},
		SiteResolver: &stubSiteResolver{site: resolved},
		StaticFS:     themeSpa(),
		ThemePages: ThemePagesDependencies{
			Themes:        store,
			Customization: &stubCustomization{document: document},
			Content:       contentStore,
			Authors:       stubThemeAuthors{},
			IPPolicy:      ip,
		},
	})
}

// middlewareIP is the narrow nil-able IP policy the tests inject.
type middlewareIP interface {
	AllowsIP(ctx context.Context, siteID, address string) (bool, error)
}

func requestFor(path string) *http.Request {
	target := httptest.NewRequest(http.MethodGet, path, nil)
	target.Host = "example.com"
	return target
}

func TestThemePageServeReportsBlockedIP(t *testing.T) {
	store, document, contentStore := themeFixture(t, "")
	calls := 0
	handler := newThemePageHandler(ThemePagesDependencies{
		Themes:        store,
		SiteResolver:  &stubSiteResolver{site: site.Site{ID: "site_1", Name: "Practacu", VisibilityMode: site.VisibilityPublic}},
		Customization: &stubCustomization{document: document},
		Content:       contentStore,
		IPPolicy:      stubIPPolicy{allowed: false, calls: &calls},
	}, middleware.TrustedProxies{})
	gin.SetMode(gin.TestMode)
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = requestFor("/")
	require.True(t, handler.serve(c))
	require.Greater(t, calls, 0)
	require.Len(t, c.Errors, 1)
	require.Equal(t, http.StatusForbidden, c.Errors[0].Err.(*apperr.Problem).Status)
}

func TestThemePageRendersHome(t *testing.T) {
	store, document, contentStore := themeFixture(t, "")
	router := themePagesRouter(t, store, document, contentStore, nil)

	response := httptest.NewRecorder()
	router.ServeHTTP(response, requestFor("/"))
	require.Equal(t, http.StatusOK, response.Code)
	require.Contains(t, response.Header().Get("Content-Type"), "text/html")
	body := response.Body.String()
	require.Contains(t, body, `class="pp-nav"`)
	require.Contains(t, body, `id="pp-theme-boot"`)
	require.Contains(t, body, "--pp-primary:#7aa2ff")
	require.NotContains(t, body, "旧标题", "the document title must be replaced")
}

func TestThemePageRendersArticle(t *testing.T) {
	store, document, contentStore := themeFixture(t, "")
	router := themePagesRouter(t, store, document, contentStore, nil)

	response := httptest.NewRecorder()
	router.ServeHTTP(response, requestFor("/hello"))
	require.Equal(t, http.StatusOK, response.Code)
	body := response.Body.String()
	require.Contains(t, body, "你好，世界")
	require.Contains(t, body, "<p>正文内容</p>")
	require.Contains(t, body, "作者甲")
	require.Contains(t, body, "随笔")
	require.Contains(t, body, `"kind":"article"`)
}

func TestThemePageFallsBackWhenNoThemeMatches(t *testing.T) {
	store, document, contentStore := themeFixture(t, "")
	store.themes = map[string]themes.InstalledTheme{} // active id is not installed
	router := themePagesRouter(t, store, document, contentStore, nil)

	response := httptest.NewRecorder()
	router.ServeHTTP(response, requestFor("/"))
	require.Equal(t, http.StatusOK, response.Code)
	require.Contains(t, response.Body.String(), "spa-root", "the SPA must answer")
	require.NotContains(t, response.Body.String(), "pp-theme-boot")
}

func TestThemePageSkipsMembersOnlySites(t *testing.T) {
	store, document, contentStore := themeFixture(t, "")
	router := testRouter(t, Dependencies{
		Config:       config.Config{AppEnv: config.EnvTest},
		SiteResolver: &stubSiteResolver{site: site.Site{ID: "site_1", Name: "Private", VisibilityMode: site.VisibilityMembersOnly}},
		ThemePages: ThemePagesDependencies{
			Themes:        store,
			Customization: &stubCustomization{document: document},
			Content:       contentStore,
		},
	})
	response := httptest.NewRecorder()
	router.ServeHTTP(response, requestFor("/"))
	require.NotContains(t, response.Body.String(), "pp-theme-boot")
}

func TestThemePageHonoursBlockedIP(t *testing.T) {
	store, document, contentStore := themeFixture(t, "")
	calls := 0
	router := themePagesRouter(t, store, document, contentStore, stubIPPolicy{allowed: false, calls: &calls})

	response := httptest.NewRecorder()
	router.ServeHTTP(response, requestFor("/"))
	require.Greater(t, calls, 0, "the IP policy must be consulted")
	require.Contains(t, response.Body.String(), "ip_blocked")
	require.Equal(t, http.StatusForbidden, response.Code)
}

func TestThemePageLetsMembersOnlyArticleFallBack(t *testing.T) {
	store, document, contentStore := themeFixture(t, "")
	item := contentStore.items["c1"]
	item.AccessMode = content.AccessMembers
	contentStore.items["c1"] = item
	router := themePagesRouter(t, store, document, contentStore, nil)

	response := httptest.NewRecorder()
	router.ServeHTTP(response, requestFor("/hello"))
	require.Equal(t, http.StatusOK, response.Code)
	require.Contains(t, response.Body.String(), "spa-root", "the SPA must own the members-only article")
	require.NotContains(t, response.Body.String(), "pp-theme-boot")
}

func TestThemePageSkipsReservedPaths(t *testing.T) {
	store, document, contentStore := themeFixture(t, "")
	router := themePagesRouter(t, store, document, contentStore, nil)

	for _, path := range []string{"/admin", "/api/v1/openapi.json", "/assets/app.js"} {
		response := httptest.NewRecorder()
		router.ServeHTTP(response, requestFor(path))
		require.NotContains(t, response.Body.String(), "pp-theme-boot", path)
	}
}

func TestThemeAssetsAreServedAndTraversalIsRefused(t *testing.T) {
	store, document, contentStore := themeFixture(t, "")
	router := themePagesRouter(t, store, document, contentStore, nil)

	response := httptest.NewRecorder()
	router.ServeHTTP(response, requestFor("/themes/aurora/assets/html/style.css"))
	require.Equal(t, http.StatusOK, response.Code)
	require.Contains(t, response.Header().Get("Content-Type"), "text/css")
	require.Equal(t, "body{color:red}", response.Body.String())

	blocked := httptest.NewRecorder()
	router.ServeHTTP(blocked, requestFor("/themes/aurora/assets/../../secret.txt"))
	require.NotEqual(t, http.StatusOK, blocked.Code)
}

func TestBaseCSSIsServed(t *testing.T) {
	store, document, contentStore := themeFixture(t, "")
	router := themePagesRouter(t, store, document, contentStore, nil)
	response := httptest.NewRecorder()
	router.ServeHTTP(response, requestFor("/theme-runtime/base.css"))
	require.Equal(t, http.StatusOK, response.Code)
	require.Contains(t, response.Body.String(), ".pp-nav")
}

func TestThemePageRejectsInvalidCustomization(t *testing.T) {
	store, _, contentStore := themeFixture(t, "")
	router := themePagesRouter(t, store, []byte(`not json`), contentStore, nil)
	response := httptest.NewRecorder()
	router.ServeHTTP(response, requestFor("/"))
	require.NotContains(t, response.Body.String(), "pp-theme-boot")
}
