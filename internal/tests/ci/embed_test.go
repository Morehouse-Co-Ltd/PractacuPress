package citests

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestFrontendIsEmbedded keeps the single-binary contract: the Go package owns
// the //go:embed directive, and the API image copies the built SPA into that
// package before compiling. Without this, the default compose stack would start
// an API that returns 404 for every page.
func TestFrontendIsEmbedded(t *testing.T) {
	root := repoRoot(t)

	embedSource, err := os.ReadFile(filepath.Join(root, "internal", "web", "embed.go"))
	if err != nil {
		t.Fatalf("read embed.go: %v", err)
	}
	if !strings.Contains(string(embedSource), "//go:embed all:dist") {
		t.Error("internal/web/embed.go does not embed all:dist")
	}

	dockerfile, err := os.ReadFile(filepath.Join(root, "Dockerfile"))
	if err != nil {
		t.Fatalf("read Dockerfile: %v", err)
	}
	text := string(dockerfile)
	for _, want := range []string{
		"AS web",
		"COPY web ./",
		"npm run build",
		"COPY --from=web /web/dist ./internal/web/dist",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("Dockerfile is missing %q", want)
		}
	}

	// Local compose builds pass VERSION=development. appVersion.ts parses the
	// imported manifest at boot, so writing "development" into version.json would
	// crash the SPA; only real release tags may stamp it, using the shared script.
	for _, want := range []string{
		"COPY scripts/stamp-version.mjs /tmp/stamp-version.mjs",
		`"$VERSION" != "development"`,
		`node /tmp/stamp-version.mjs --dist public --version "$VERSION"`,
	} {
		if !strings.Contains(text, want) {
			t.Errorf("Dockerfile web stage is missing %q", want)
		}
	}
	if strings.Contains(text, "j.version=") || strings.Contains(text, "j.style=") {
		t.Error("Dockerfile must not carry a second version parser; use scripts/stamp-version.mjs")
	}

	compose, err := os.ReadFile(filepath.Join(root, "docker-compose.yml"))
	if err != nil {
		t.Fatalf("read docker-compose.yml: %v", err)
	}
	if !strings.Contains(string(compose), `"127.0.0.1:${PP_HTTP_PORT:-8080}:8080"`) {
		t.Error("compose must publish the API (which serves the embedded SPA) on 8080")
	}
	if strings.Contains(string(compose), "web:") {
		t.Error("compose must not define a separate web service; the API serves the embedded SPA")
	}
}

// TestReleaseShipsServerWithMaintenanceBinaries pins the merged release layout.
//
// The HTTP server is the product entrypoint and still dispatches every operator
// subcommand (`migrate`, `seed`, `backup`, `media-gc`, `searchindex`) when it is
// invoked as `practacu-press <command>`. The packaging scripts also build the
// standalone maintenance executables the Linux/macOS installers stage in
// `bin/`, so both invocation styles work in a release. This test fails when
// either half of that contract drifts.
func TestReleaseShipsServerWithMaintenanceBinaries(t *testing.T) {
	root := repoRoot(t)

	read := func(relative string) string {
		t.Helper()
		data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(relative)))
		if err != nil {
			t.Fatalf("read %s: %v", relative, err)
		}
		return string(data)
	}

	server := read("cmd/server/main.go")
	for _, want := range []string{"operator.Known(command)", "operator.Run(command, os.Args[2:])"} {
		if !strings.Contains(server, want) {
			t.Errorf("cmd/server/main.go is missing %q; the server no longer dispatches subcommands", want)
		}
	}

	dockerfile := read("Dockerfile")
	if !strings.Contains(dockerfile, "-o /out/practacu-press ./cmd/server") {
		t.Error("Dockerfile must build cmd/server as /out/practacu-press")
	}
	if !strings.Contains(dockerfile, "http://127.0.0.1:8080/api/healthz") {
		t.Error("Dockerfile healthcheck must probe /api/healthz; /healthz is not a route and marks every container unhealthy")
	}
	for _, command := range []string{
		"./cmd/migrate", "./cmd/seed", "./cmd/backup", "./cmd/media-gc", "./cmd/searchindex",
	} {
		if !strings.Contains(dockerfile, command) {
			t.Errorf("Dockerfile must also build %s; the image ships the maintenance executables", command)
		}
	}

	for _, script := range []string{
		"scripts/package-linux.mjs",
		"scripts/package-macos.mjs",
	} {
		body := read(script)
		if !strings.Contains(body, "'./cmd/server'") {
			t.Errorf("%s must build ./cmd/server", script)
		}
		for _, binary := range []string{
			"practacu-migrate", "practacu-seed", "practacu-backup",
			"practacu-media-gc", "practacu-searchindex",
		} {
			if !strings.Contains(body, binary) {
				t.Errorf("%s must stage %s; the installer expects it in bin/", script, binary)
			}
		}
	}

	installer := read("deploy/linux/install.sh")
	if !strings.Contains(installer, "bin/practacu-seed") {
		t.Error("install.sh must seed through the practacu-seed binary shipped in bin/")
	}
}

// TestRepositoryBackendEntrypoints keeps the source tree matching that release:
// cmd/server is the HTTP entrypoint and each maintenance command has its own
// main package, which is what the packaging scripts build.
func TestRepositoryBackendEntrypoints(t *testing.T) {
	root := repoRoot(t)
	for _, name := range []string{"server", "migrate", "seed", "backup", "media-gc", "searchindex"} {
		main := filepath.Join(root, "cmd", name, "main.go")
		info, err := os.Stat(main)
		if err != nil || info.IsDir() {
			t.Fatalf("cmd/%s/main.go is missing; the release builds that command", name)
		}
	}
}
