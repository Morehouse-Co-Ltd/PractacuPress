package safezip

import (
	"archive/zip"
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func zipBytes(t *testing.T, entries map[string]string) []byte {
	t.Helper()
	buffer := &bytes.Buffer{}
	writer := zip.NewWriter(buffer)
	for name, data := range entries {
		file, err := writer.Create(name)
		require.NoError(t, err)
		_, err = file.Write([]byte(data))
		require.NoError(t, err)
	}
	require.NoError(t, writer.Close())
	return buffer.Bytes()
}

func TestSafeNameAcceptsNormalEntries(t *testing.T) {
	cases := map[string]struct {
		want  string
		isDir bool
	}{
		"theme.json":          {want: "theme.json"},
		"assets/html/a.css":   {want: "assets/html/a.css"},
		`assets\html\a.css`:   {want: "assets/html/a.css"},
		"assets/html/":        {want: "assets/html", isDir: true},
		"page/about.html":     {want: "page/about.html"},
		"assets/image_v2.png": {want: "assets/image_v2.png"},
	}
	for raw, expected := range cases {
		name, isDir, err := SafeName(raw)
		require.NoError(t, err, raw)
		require.Equal(t, expected.want, name, raw)
		require.Equal(t, expected.isDir, isDir, raw)
	}
}

func TestSafeNameRejectsUnsafeEntries(t *testing.T) {
	for name := range map[string]struct{}{
		"":                    {},
		"../escape.txt":       {},
		"frontend/../../x":    {},
		`frontend\..\..\x`:    {},
		"/escape.txt":         {},
		`\escape.txt`:         {},
		"CON":                 {},
		"aux.txt":             {},
		"a/folder.":           {},
		"a/trailing ":         {},
		"a/na\x00me":          {},
		"C:/windows/system32": {},
		"a:stream":            {},
	} {
		_, _, err := SafeName(name)
		require.ErrorIs(t, err, ErrInvalid, name)
	}
}

func TestReadBounds(t *testing.T) {
	_, err := Read(bytes.NewReader(nil), 10)
	require.ErrorIs(t, err, ErrInvalid)

	_, err = Read(bytes.NewReader([]byte("12345678901")), 10)
	require.ErrorIs(t, err, ErrTooLarge)

	data, err := Read(bytes.NewReader([]byte("12345")), 10)
	require.NoError(t, err)
	require.Equal(t, "12345", string(data))
}

func TestExtractWritesFilesAndEnforcesLimits(t *testing.T) {
	raw := zipBytes(t, map[string]string{
		"theme.json":        "{}",
		"assets/html/a.css": "body{}",
		"assets/html/":      "",
	})
	archive, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	require.NoError(t, err)

	root := t.TempDir()
	files, err := Extract(archive, root, Limits{})
	require.NoError(t, err)
	require.Equal(t, 2, files)
	body, err := os.ReadFile(filepath.Join(root, "assets", "html", "a.css"))
	require.NoError(t, err)
	require.Equal(t, "body{}", string(body))

	_, err = Extract(archive, t.TempDir(), Limits{MaxFiles: 1})
	require.ErrorIs(t, err, ErrInvalid)

	_, err = Extract(archive, t.TempDir(), Limits{MaxUnpacked: 1})
	require.ErrorIs(t, err, ErrTooLarge)
}

func TestExtractRejectsSymlink(t *testing.T) {
	buffer := &bytes.Buffer{}
	writer := zip.NewWriter(buffer)
	header := &zip.FileHeader{Name: "link"}
	header.SetMode(os.ModeSymlink | 0o777)
	entry, err := writer.CreateHeader(header)
	require.NoError(t, err)
	_, err = entry.Write([]byte("theme.json"))
	require.NoError(t, err)
	require.NoError(t, writer.Close())

	archive, err := zip.NewReader(bytes.NewReader(buffer.Bytes()), int64(buffer.Len()))
	require.NoError(t, err)
	_, err = Extract(archive, t.TempDir(), Limits{})
	require.True(t, errors.Is(err, ErrInvalid))
}
