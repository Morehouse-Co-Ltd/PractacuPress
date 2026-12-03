package themes

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	ginmiddleware "github.com/practacu/practacu-press/internal/transport/http/gin/middleware"
)

const testRoleKey = "themes.test.role"

type fakeService struct {
	items []CatalogTheme
	calls []string

	theme  *InstalledTheme
	source []byte

	importResult CatalogTheme
	importErr    error
	importBytes  int64
	importData   []byte

	removeErr error
	removeID  string

	archiveErr error
	archiveID  string
	archive    []byte
}

func (f *fakeService) List() []CatalogTheme {
	f.calls = append(f.calls, "list")
	return f.items
}

func (f *fakeService) Catalog(id string) (CatalogTheme, bool) {
	f.calls = append(f.calls, "catalog:"+id)
	for _, item := range f.items {
		if item.ID == id {
			return item, true
		}
	}
	return CatalogTheme{}, false
}

func (f *fakeService) Get(id string) (InstalledTheme, bool) {
	f.calls = append(f.calls, "get:"+id)
	if f.theme != nil && f.theme.Manifest.ID == id {
		return *f.theme, true
	}
	for _, item := range f.items {
		if item.ID == id {
			return InstalledTheme{Manifest: Manifest{ID: item.ID, Name: item.Name}}, true
		}
	}
	return InstalledTheme{}, false
}

func (f *fakeService) ReadFile(string, string) ([]byte, error) {
	if f.source != nil {
		return f.source, nil
	}
	return nil, ErrNotFound
}

func (f *fakeService) Import(reader io.Reader, maxBytes int64) (CatalogTheme, error) {
	f.calls = append(f.calls, "import")
	data, err := io.ReadAll(reader)
	if err != nil {
		return CatalogTheme{}, err
	}
	f.importData = data
	f.importBytes = maxBytes
	return f.importResult, f.importErr
}

func (f *fakeService) Remove(id string) error {
	f.calls = append(f.calls, "remove")
	f.removeID = id
	return f.removeErr
}

func (f *fakeService) WriteArchive(w io.Writer, id string) error {
	f.calls = append(f.calls, "archive:"+id)
	f.archiveID = id
	if f.archiveErr != nil {
		return f.archiveErr
	}
	_, err := w.Write(f.archive)
	return err
}

type fakeUsage struct {
	sites []string
	err   error
}

func (f *fakeUsage) SitesUsingTheme(_ context.Context, _ string) ([]string, error) {
	return f.sites, f.err
}

func newTestRouter(t *testing.T, service Service, usage UsageChecker) *gin.Engine {
	t.Helper()
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(ginmiddleware.ErrorHandler(nil))
	handler := NewHandler(service, HandlerConfig{
		Principal: func(c *gin.Context) (string, bool) {
			role, ok := c.Get(testRoleKey)
			if !ok {
				return "", false
			}
			value, ok := role.(string)
			return value, ok
		},
		Usage: usage,
	})
	handler.Routes(router, func(c *gin.Context) {
		if role := c.GetHeader("X-Test-Role"); role != "" {
			c.Set(testRoleKey, role)
		}
		c.Next()
	})
	return router
}

func serve(router *gin.Engine, request *http.Request) *httptest.ResponseRecorder {
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	return recorder
}

func request(t *testing.T, method, path, role string, body io.Reader) *http.Request {
	t.Helper()
	req := httptest.NewRequest(method, path, body)
	if role != "" {
		req.Header.Set("X-Test-Role", role)
	}
	return req
}

func multipartPackage(t *testing.T, name string, data []byte) (*bytes.Buffer, string) {
	t.Helper()
	buffer := &bytes.Buffer{}
	writer := multipart.NewWriter(buffer)
	part, err := writer.CreateFormFile("package", name)
	require.NoError(t, err)
	_, err = part.Write(data)
	require.NoError(t, err)
	require.NoError(t, writer.Close())
	return buffer, writer.FormDataContentType()
}

func TestListAndGetArePublic(t *testing.T) {
	service := &fakeService{items: []CatalogTheme{{ID: "aurora", Name: "Aurora"}}}
	router := newTestRouter(t, service, nil)

	list := serve(router, request(t, http.MethodGet, "/themes", "", nil))
	require.Equal(t, http.StatusOK, list.Code)
	require.Contains(t, list.Body.String(), `"aurora"`)

	one := serve(router, request(t, http.MethodGet, "/themes/aurora", "", nil))
	require.Equal(t, http.StatusOK, one.Code)
	require.Contains(t, one.Body.String(), `"Aurora"`)

	missing := serve(router, request(t, http.MethodGet, "/themes/missing", "", nil))
	require.Equal(t, http.StatusNotFound, missing.Code)
}

func TestImportRequiresPlatformAdmin(t *testing.T) {
	service := &fakeService{importResult: CatalogTheme{ID: "aurora"}}
	router := newTestRouter(t, service, nil)
	body, contentType := multipartPackage(t, "aurora.zip", []byte("zip-bytes"))
	req := request(t, http.MethodPost, "/themes/import", "site_admin", body)
	req.Header.Set("Content-Type", contentType)
	require.Equal(t, http.StatusForbidden, serve(router, req).Code)

	body, contentType = multipartPackage(t, "aurora.zip", []byte("zip-bytes"))
	req = request(t, http.MethodPost, "/themes/import", "platform_admin", body)
	req.Header.Set("Content-Type", contentType)
	response := serve(router, req)
	require.Equal(t, http.StatusCreated, response.Code)
	require.Equal(t, []byte("zip-bytes"), service.importData)
	require.Equal(t, MaxUploadBytes, service.importBytes)
}

func TestImportMapsInvalidPackage(t *testing.T) {
	service := &fakeService{importErr: errors.Join(ErrInvalidPackage, errors.New("theme.json is missing"))}
	router := newTestRouter(t, service, nil)
	body, contentType := multipartPackage(t, "bad.zip", []byte("x"))
	req := request(t, http.MethodPost, "/themes/import", "platform_admin", body)
	req.Header.Set("Content-Type", contentType)
	response := serve(router, req)
	require.Equal(t, http.StatusBadRequest, response.Code)
	require.Contains(t, response.Body.String(), "invalid_theme_package")
	require.NotContains(t, response.Body.String(), "theme.json is missing")
}

func TestDeleteRefusesThemeInUse(t *testing.T) {
	service := &fakeService{items: []CatalogTheme{{ID: "aurora"}}}
	router := newTestRouter(t, service, &fakeUsage{sites: []string{"site_1", "site_2"}})

	response := serve(router, request(t, http.MethodDelete, "/themes/aurora", "platform_admin", nil))
	require.Equal(t, http.StatusConflict, response.Code)
	require.Contains(t, response.Body.String(), "theme_in_use")
	require.Contains(t, response.Body.String(), "site_1")
	require.NotContains(t, service.calls, "remove", "a refused delete must not reach the store")
}

func TestDeleteAndArchiveRequirePlatformAdmin(t *testing.T) {
	service := &fakeService{items: []CatalogTheme{{ID: "aurora"}}, archive: []byte("zip")}
	router := newTestRouter(t, service, nil)

	require.Equal(t, http.StatusForbidden,
		serve(router, request(t, http.MethodDelete, "/themes/aurora", "site_admin", nil)).Code)
	require.Equal(t, http.StatusNoContent,
		serve(router, request(t, http.MethodDelete, "/themes/aurora", "platform_admin", nil)).Code)
	require.Equal(t, "aurora", service.removeID)

	require.Equal(t, http.StatusForbidden,
		serve(router, request(t, http.MethodGet, "/themes/aurora/archive", "site_admin", nil)).Code)
	archive := serve(router, request(t, http.MethodGet, "/themes/aurora/archive", "platform_admin", nil))
	require.Equal(t, http.StatusOK, archive.Code)
	require.Equal(t, "application/zip", archive.Header().Get("Content-Type"))
	require.Contains(t, archive.Header().Get("Content-Disposition"), "practacu-theme-aurora.zip")
	require.Equal(t, []byte("zip"), archive.Body.Bytes())
}

func TestProblemBodyIsJSON(t *testing.T) {
	service := &fakeService{}
	router := newTestRouter(t, service, nil)
	response := serve(router, request(t, http.MethodPost, "/themes/import", "", nil))
	require.Equal(t, http.StatusUnauthorized, response.Code)
	var problem map[string]any
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &problem))
	require.Equal(t, "unauthenticated", problem["code"])
}
