package perf_test

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"testing"
	"time"

	"github.com/h-t-a/jvm/internal/cli"
	"github.com/h-t-a/jvm/internal/config"
	"github.com/h-t-a/jvm/internal/download"
	"github.com/h-t-a/jvm/internal/platform"
	"github.com/h-t-a/jvm/internal/shell"
	"github.com/h-t-a/jvm/internal/spec"
	"github.com/h-t-a/jvm/internal/store"
	"github.com/h-t-a/jvm/internal/vendor"
)

func setupPerfFixture(tb testing.TB) (*cli.App, *config.Config, string) {
	tb.Helper()
	home := filepath.Join(tb.TempDir(), ".jvm")
	st := store.New(home)
	if err := st.EnsureLayout(); err != nil {
		tb.Fatal(err)
	}
	javaBin := platform.JavaBinaryName(runtime.GOOS)
	stage := filepath.Join(st.TmpDir(), "stage-21")
	jdkDir := filepath.Join(stage, "jdk-21.0.10+7", "bin")
	if err := os.MkdirAll(jdkDir, 0o755); err != nil {
		tb.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(jdkDir, javaBin), []byte("stub"), 0o755); err != nil {
		tb.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stage, "jdk-21.0.10+7", "release"), []byte("JAVA_VERSION=\"21.0.10\"\nIMPLEMENTOR=\"Eclipse Adoptium\"\n"), 0o644); err != nil {
		tb.Fatal(err)
	}
	jdk, err := st.InstallFromDir("temurin-21.0.10+7", "temurin", "21.0.10+7", 21, stage)
	if err != nil {
		tb.Fatal(err)
	}
	if err := st.SetDefault(jdk.JavaHome); err != nil {
		tb.Fatal(err)
	}

	projDir := tb.TempDir()
	nested := filepath.Join(projDir, "services", "payments", "src")
	if err := os.MkdirAll(nested, 0o755); err != nil {
		tb.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(projDir, ".jvmrc"), []byte("temurin@21\n"), 0o644); err != nil {
		tb.Fatal(err)
	}

	cfg := &config.Config{
		SchemaVersion:     1,
		DefaultVendor:     "temurin",
		OfflineMirrorOnly: true,
		CacheTTLSeconds:   3600,
		Aliases:           map[string]string{"lts": "temurin@21"},
		Mirrors:           map[string]string{},
	}
	dl, err := download.NewClient(download.Options{})
	if err != nil {
		tb.Fatal(err)
	}
	p, err := platform.Current()
	if err != nil {
		tb.Fatal(err)
	}
	app := &cli.App{
		Home:     home,
		Stdout:   &bytes.Buffer{},
		Stderr:   &bytes.Buffer{},
		Platform: p,
		Config:   cfg,
		Download: dl,
		Registry: vendor.NewRegistry(cfg, dl, st.CacheDir()),
		Store:    st,
		Version:  "0.1.0-bench",
		CWD:      nested,
		ScanOS:   func() []store.InstalledJDK { return nil },
	}
	return app, cfg, nested
}

func BenchmarkSpecParse(b *testing.B) {
	cfg := &config.Config{SchemaVersion: 1, DefaultVendor: "temurin", Aliases: map[string]string{"lts": "temurin@21"}}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := spec.Parse("lts", cfg); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkJvmrcWalk(b *testing.B) {
	_, cfg, nested := setupPerfFixture(b)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := spec.ResolveFromDir(nested, cfg); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkDeduplicatePath(b *testing.B) {
	base := "/Users/dev/.jvm/versions/temurin-17/bin:/usr/local/bin:/usr/bin:/bin"
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = shell.DeduplicatePath(base, "/Users/dev/.jvm", "/Users/dev/.jvm/versions/temurin-21/bin", ':')
	}
}

func BenchmarkCLIEnvUse(b *testing.B) {
	app, _, _ := setupPerfFixture(b)
	ctx := context.Background()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		var out, errBuf bytes.Buffer
		app.Stdout = &out
		app.Stderr = &errBuf
		if code := app.Run(ctx, []string{"__env", "zsh", "use", "--quiet"}); code != 0 {
			b.Fatalf("exit %d: %s", code, errBuf.String())
		}
	}
}

// Verifies [REQ-002-06]: SPEC-001 Section 7 hot-path p95 SLAs (< 30 ms for local switch, < 100 ms for jvm ls).
func TestReq002_06_HotPathLatencySLA(t *testing.T) {
	app, _, _ := setupPerfFixture(t)
	ctx := context.Background()
	const samples = 50

	useSamples := make([]time.Duration, samples)
	lsSamples := make([]time.Duration, samples)

	for i := 0; i < samples; i++ {
		var out, errBuf bytes.Buffer
		app.Stdout = &out
		app.Stderr = &errBuf
		start := time.Now()
		if code := app.Run(ctx, []string{"__env", "zsh", "use", "--quiet"}); code != 0 {
			t.Fatalf("__env use failed: %s", errBuf.String())
		}
		useSamples[i] = time.Since(start)

		out.Reset()
		errBuf.Reset()
		start = time.Now()
		if code := app.Run(ctx, []string{"ls"}); code != 0 {
			t.Fatalf("ls failed: %s", errBuf.String())
		}
		lsSamples[i] = time.Since(start)
	}

	sort.Slice(useSamples, func(i, j int) bool { return useSamples[i] < useSamples[j] })
	sort.Slice(lsSamples, func(i, j int) bool { return lsSamples[i] < lsSamples[j] })

	p95Idx := (samples * 95) / 100
	useP95 := useSamples[p95Idx]
	lsP95 := lsSamples[p95Idx]

	t.Logf("SLA telemetry (N=%d): __env_use p50=%s p95=%s | ls p50=%s p95=%s",
		samples, useSamples[samples/2], useP95, lsSamples[samples/2], lsP95)

	if useP95 > 30*time.Millisecond {
		t.Fatalf("__env use p95 = %s, exceeds 30ms SLA", useP95)
	}
	if lsP95 > 100*time.Millisecond {
		t.Fatalf("jvm ls p95 = %s, exceeds 100ms SLA", lsP95)
	}
}
