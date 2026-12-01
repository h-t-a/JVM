package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/h-t-a/jvm/internal/config"
	"github.com/h-t-a/jvm/internal/discover"
	"github.com/h-t-a/jvm/internal/download"
	"github.com/h-t-a/jvm/internal/extract"
	"github.com/h-t-a/jvm/internal/platform"
	"github.com/h-t-a/jvm/internal/shell"
	"github.com/h-t-a/jvm/internal/spec"
	"github.com/h-t-a/jvm/internal/store"
	"github.com/h-t-a/jvm/internal/vendor"
)

// App encapsulates CLI dependencies for deterministic testing and execution.
type App struct {
	Home     string
	Stdout   io.Writer
	Stderr   io.Writer
	Platform platform.Info
	Config   *config.Config
	Download *download.Client
	Registry *vendor.Registry
	Store    *store.Store
	Version  string
	Commit   string
	Date     string
	CWD      string
	ScanOS   func() []store.InstalledJDK
}

// NewApp constructs a production App from the local environment.
func NewApp(home, version, commit, date string, stdout, stderr io.Writer) (*App, error) {
	if home == "" {
		var err error
		home, err = platform.DefaultHome()
		if err != nil {
			return nil, err
		}
	}
	p, err := platform.Current()
	if err != nil {
		return nil, err
	}
	cfg, err := config.Load(home)
	if err != nil {
		return nil, err
	}
	dl, err := download.NewClient(download.Options{})
	if err != nil {
		return nil, err
	}
	st := store.New(home)
	reg := vendor.NewRegistry(cfg, dl, st.CacheDir())
	cwd, _ := os.Getwd()

	return &App{
		Home:     home,
		Stdout:   stdout,
		Stderr:   stderr,
		Platform: p,
		Config:   cfg,
		Download: dl,
		Registry: reg,
		Store:    st,
		Version:  version,
		Commit:   commit,
		Date:     date,
		CWD:      cwd,
		ScanOS:   discover.ScanSystem,
	}, nil
}

// Run dispatches CLI arguments and returns a POSIX exit code.
func (a *App) Run(ctx context.Context, args []string) int {
	if len(args) == 0 {
		a.printUsage()
		return 0
	}

	cmd := strings.ToLower(args[0])
	rest := args[1:]

	var err error
	switch cmd {
	case "ls", "list":
		err = a.cmdList()
	case "ls-remote":
		err = a.cmdListRemote(ctx, rest)
	case "install", "i":
		err = a.cmdInstall(ctx, rest)
	case "use":
		err = a.cmdUse(ctx, rest)
	case "default":
		err = a.cmdDefault(rest)
	case "current":
		err = a.cmdCurrent()
	case "uninstall", "rm":
		err = a.cmdUninstall(rest)
	case "import":
		err = a.cmdImport(rest)
	case "init":
		err = a.cmdInit(rest)
	case "doctor":
		err = a.cmdDoctor()
	case "config":
		err = a.cmdConfig()
	case "version", "-v", "--version":
		err = a.cmdVersion()
	case "__env":
		err = a.cmdEmitEnv(ctx, rest)
	case "help", "-h", "--help":
		a.printUsage()
		return 0
	default:
		err = fmt.Errorf("unknown command %q (run 'jvm help' for usage)", cmd)
	}

	if err != nil {
		fmt.Fprintf(a.Stderr, "error: %v\n", err)
		return 1
	}
	return 0
}

func (a *App) printUsage() {
	fmt.Fprint(a.Stdout, `jvm — Cross-Platform Java Version Manager

Usage:
  jvm ls | list                         List managed, imported, and detected OS JDKs
  jvm ls-remote [--vendor V] [--refresh] Browse downloadable JDK releases
  jvm install | i <spec> [--refresh]    Download, verify SHA-256, and install a JDK
  jvm use [spec] [--install]            Switch JDK for current terminal (reads .jvmrc if omitted)
  jvm default <spec>                    Set global user default JDK (~/.jvm/current)
  jvm current                           Show active JDK, vendor, JAVA_HOME, and source
  jvm uninstall | rm <spec>             Remove a managed JDK (never deletes system JDKs)
  jvm import <path> [--alias name]      Register an existing OS JDK without copying files
  jvm init [zsh|bash|powershell|cmd] [--auto] [--apply] [--profile path]
                                        Output or apply shell integration hook
  jvm doctor                            Check JAVA_HOME, PATH, current link, and config health
  jvm config                            Display merged effective configuration
  jvm version                           Print jvm version and detected platform
`)
}

func (a *App) allSystemJDKs() []store.InstalledJDK {
	if a.ScanOS == nil {
		return nil
	}
	return a.ScanOS()
}

func (a *App) cmdList() error {
	managed, err := a.Store.ListManaged()
	if err != nil {
		return err
	}
	imported, err := a.Store.ListImports()
	if err != nil {
		return err
	}
	system := a.allSystemJDKs()

	defaultHome, _ := a.Store.ReadDefault()
	activeHome := strings.TrimSpace(os.Getenv("JAVA_HOME"))
	if activeHome == "" {
		activeHome = defaultHome
	}

	all := make([]store.InstalledJDK, 0, len(managed)+len(imported)+len(system))
	all = append(all, managed...)
	all = append(all, imported...)
	all = append(all, system...)

	if len(all) == 0 {
		fmt.Fprintln(a.Stdout, "No JDKs found. Run: jvm ls-remote && jvm install 21")
		return nil
	}

	for _, jdk := range all {
		marker := "  "
		if sameJavaHome(activeHome, jdk.JavaHome) {
			marker = "* "
		}
		defTag := ""
		if sameJavaHome(defaultHome, jdk.JavaHome) {
			defTag = " (default)"
		}
		fmt.Fprintf(a.Stdout, "%s%-10s %-18s [%s]%s  %s\n", marker, jdk.Vendor, jdk.Version, jdk.Kind, defTag, jdk.JavaHome)
	}
	return nil
}

func sameJavaHome(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	ca := resolveJavaHomePath(a)
	cb := resolveJavaHomePath(b)
	if runtime.GOOS == "windows" {
		return strings.EqualFold(ca, cb)
	}
	return ca == cb
}

func resolveJavaHomePath(p string) string {
	cur := filepath.Clean(p)
	// Since Go 1.23+ (winsymlink=1), filepath.EvalSymlinks does not expand Windows
	// IO_REPARSE_TAG_MOUNT_POINT directory junctions, whereas os.Readlink reads them directly.
	for range 8 {
		target, err := os.Readlink(cur)
		if err != nil || target == "" {
			break
		}
		target = strings.TrimPrefix(target, `\??\`)
		if !filepath.IsAbs(target) {
			target = filepath.Join(filepath.Dir(cur), target)
		}
		cur = filepath.Clean(target)
	}
	if evaled, err := filepath.EvalSymlinks(cur); err == nil {
		cur = filepath.Clean(evaled)
	}
	return cur
}

func (a *App) cmdListRemote(ctx context.Context, args []string) error {
	var vendorFilter string
	var refresh bool
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--refresh":
			refresh = true
		case "--vendor":
			if i+1 >= len(args) {
				return errors.New("--vendor requires a value")
			}
			i++
			vendorFilter = args[i]
		default:
			if strings.HasPrefix(args[i], "-") {
				return fmt.Errorf("unknown flag %q", args[i])
			}
			vendorFilter = args[i]
		}
	}

	rels, err := a.Registry.ListRemote(ctx, vendorFilter, a.Platform, refresh)
	if err != nil {
		return err
	}
	if len(rels) == 0 {
		fmt.Fprintf(a.Stdout, "No remote releases found for %s\n", a.Platform.String())
		return nil
	}
	fmt.Fprintf(a.Stdout, "Available JDKs for %s:\n", a.Platform.String())
	for _, r := range rels {
		fmt.Fprintf(a.Stdout, "  %-10s %-20s (JDK %-2d) [%s]\n", r.Vendor, r.Version, r.Major, r.Format)
	}
	return nil
}

func (a *App) cmdInstall(ctx context.Context, args []string) error {
	var rawSpec string
	var refresh bool
	for _, arg := range args {
		if arg == "--refresh" {
			refresh = true
			continue
		}
		if strings.HasPrefix(arg, "-") {
			return fmt.Errorf("unknown flag %q", arg)
		}
		rawSpec = arg
	}

	sp, err := a.resolveSpecOrFile(rawSpec)
	if err != nil {
		return err
	}
	_, err = a.installSpec(ctx, sp, refresh)
	return err
}

func (a *App) installSpec(ctx context.Context, sp spec.Spec, refresh bool) (*store.InstalledJDK, error) {
	if err := a.Store.EnsureLayout(); err != nil {
		return nil, err
	}

	rel, err := a.Registry.Resolve(ctx, sp, a.Platform, refresh)
	if err != nil {
		return nil, err
	}

	// Idempotent check before acquiring lock / hitting network.
	if managed, err := a.Store.ListManaged(); err == nil {
		for _, m := range managed {
			if m.ID == rel.ID() {
				fmt.Fprintf(a.Stdout, "JDK %s@%s is already installed at %s\n", m.Vendor, m.Version, m.JavaHome)
				return &m, nil
			}
		}
	}

	unlock, err := a.Store.Lock(rel.ID())
	if err != nil {
		return nil, err
	}
	defer unlock()

	tmpDir, err := os.MkdirTemp(a.Store.TmpDir(), "install-*")
	if err != nil {
		return nil, fmt.Errorf("create staging dir: %w", err)
	}
	defer os.RemoveAll(tmpDir)

	archivePath := filepath.Join(tmpDir, "archive."+rel.Format)
	fmt.Fprintf(a.Stdout, "Downloading %s@%s (%s)...\n", rel.Vendor, rel.Version, a.Platform.String())
	if err := a.Download.DownloadVerified(ctx, rel.URL, archivePath, rel.SHA256); err != nil {
		return nil, err
	}
	fmt.Fprintf(a.Stdout, "SHA-256 verified (%s...)\n", rel.SHA256[:12])

	unpackDir := filepath.Join(tmpDir, "unpacked")
	if err := extract.Extract(archivePath, rel.Format, unpackDir); err != nil {
		return nil, fmt.Errorf("extract archive: %w", err)
	}

	jdk, err := a.Store.InstallFromDir(rel.ID(), rel.Vendor, rel.Version, rel.Major, unpackDir)
	if err != nil {
		return nil, err
	}

	if def, _ := a.Store.ReadDefault(); def == "" {
		_ = a.Store.SetDefault(jdk.JavaHome)
	}

	fmt.Fprintf(a.Stdout, "Installed %s@%s -> %s\n", jdk.Vendor, jdk.Version, jdk.JavaHome)
	return jdk, nil
}

func (a *App) cmdUse(ctx context.Context, args []string) error {
	rawSpec, autoInstall, _, err := parseUseArgs(args)
	if err != nil {
		return err
	}
	jdk, err := a.resolveInstalledForUse(ctx, rawSpec, autoInstall)
	if err != nil {
		return err
	}
	fmt.Fprintf(a.Stdout, "Resolved %s@%s (%s)\n", jdk.Vendor, jdk.Version, jdk.JavaHome)
	fmt.Fprintln(a.Stdout, "Note: ensure shell integration is active (`jvm init --apply`) so `jvm use` updates your current terminal.")
	return nil
}

func (a *App) cmdEmitEnv(ctx context.Context, args []string) error {
	if len(args) < 2 || args[1] != "use" {
		return errors.New("usage: jvm __env <shell> use [spec] [--install] [--quiet]")
	}
	sh, err := shell.ParseShell(args[0])
	if err != nil {
		return err
	}
	rawSpec, autoInstall, quiet, err := parseUseArgs(args[2:])
	if err != nil {
		return err
	}
	jdk, err := a.resolveInstalledForUse(ctx, rawSpec, autoInstall)
	if err != nil {
		if quiet {
			return err
		}
		return err
	}
	fmt.Fprint(a.Stdout, shell.FormatUseEnv(sh, jdk.JavaHome, os.Getenv("PATH"), a.Home))
	if !quiet {
		fmt.Fprintf(a.Stderr, "Now using %s@%s (%s)\n", jdk.Vendor, jdk.Version, jdk.JavaHome)
	}
	return nil
}

func parseUseArgs(args []string) (rawSpec string, autoInstall, quiet bool, err error) {
	for _, arg := range args {
		switch arg {
		case "--install":
			autoInstall = true
		case "--quiet":
			quiet = true
		default:
			if strings.HasPrefix(arg, "-") {
				return "", false, false, fmt.Errorf("unknown flag %q", arg)
			}
			rawSpec = arg
		}
	}
	return rawSpec, autoInstall, quiet, nil
}

func (a *App) resolveInstalledForUse(ctx context.Context, rawSpec string, autoInstall bool) (*store.InstalledJDK, error) {
	sp, err := a.resolveSpecOrFile(rawSpec)
	if err != nil {
		return nil, err
	}
	found, err := a.Store.FindMatching(sp, a.allSystemJDKs())
	if err != nil {
		return nil, err
	}
	if found != nil {
		return found, nil
	}
	if autoInstall {
		return a.installSpec(ctx, sp, false)
	}
	display := rawSpec
	if display == "" {
		display = sp.String()
	}
	return nil, fmt.Errorf("JDK %s is not installed. Run: jvm install %s", sp.String(), display)
}

func (a *App) cmdDefault(args []string) error {
	if len(args) == 0 {
		cur, err := a.Store.ReadDefault()
		if err != nil {
			return err
		}
		if cur == "" {
			fmt.Fprintln(a.Stdout, "No global default JDK set. Run: jvm default <version>")
			return nil
		}
		fmt.Fprintln(a.Stdout, cur)
		return nil
	}

	sp, err := spec.Parse(args[0], a.Config)
	if err != nil {
		return err
	}
	found, err := a.Store.FindMatching(sp, a.allSystemJDKs())
	if err != nil {
		return err
	}
	if found == nil {
		return fmt.Errorf("JDK %s is not installed. Run: jvm install %s", sp.String(), args[0])
	}
	if err := a.Store.SetDefault(found.JavaHome); err != nil {
		return err
	}
	fmt.Fprintf(a.Stdout, "Default JDK set to %s@%s (%s)\n", found.Vendor, found.Version, found.JavaHome)
	return nil
}

func (a *App) cmdCurrent() error {
	if envHome := strings.TrimSpace(os.Getenv("JAVA_HOME")); envHome != "" {
		if jdk := a.lookupByHome(envHome); jdk != nil {
			fmt.Fprintf(a.Stdout, "%s@%s (%s) [source: session JAVA_HOME]\n", jdk.Vendor, jdk.Version, jdk.JavaHome)
			return nil
		}
		fmt.Fprintf(a.Stdout, "external (%s) [source: session JAVA_HOME]\n", envHome)
		return nil
	}

	if res, err := spec.ResolveFromDir(a.CWD, a.Config); err == nil && res != nil {
		if found, _ := a.Store.FindMatching(res.Spec, a.allSystemJDKs()); found != nil {
			fmt.Fprintf(a.Stdout, "%s@%s (%s) [source: %s]\n", found.Vendor, found.Version, found.JavaHome, res.SourcePath)
			return nil
		}
		fmt.Fprintf(a.Stdout, "%s (not installed) [source: %s]\n", res.Spec.String(), res.SourcePath)
		return nil
	}

	if def, err := a.Store.ReadDefault(); err == nil && def != "" {
		if jdk := a.lookupByHome(def); jdk != nil {
			fmt.Fprintf(a.Stdout, "%s@%s (%s) [source: default]\n", jdk.Vendor, jdk.Version, jdk.JavaHome)
			return nil
		}
		fmt.Fprintf(a.Stdout, "default (%s)\n", def)
		return nil
	}

	fmt.Fprintln(a.Stdout, "No active JDK configured. Run: jvm install 21")
	return nil
}

func (a *App) lookupByHome(javaHome string) *store.InstalledJDK {
	managed, _ := a.Store.ListManaged()
	imported, _ := a.Store.ListImports()
	all := append(append(managed, imported...), a.allSystemJDKs()...)
	for _, jdk := range all {
		if sameJavaHome(javaHome, jdk.JavaHome) {
			c := jdk
			return &c
		}
	}
	return nil
}

func (a *App) cmdUninstall(args []string) error {
	if len(args) == 0 {
		return errors.New("usage: jvm uninstall <spec>")
	}
	raw := args[0]

	// Direct ID match first, else spec match.
	managed, err := a.Store.ListManaged()
	if err != nil {
		return err
	}
	for _, m := range managed {
		if m.ID == raw {
			if err := a.Store.Uninstall(m.ID); err != nil {
				return err
			}
			fmt.Fprintf(a.Stdout, "Uninstalled %s@%s\n", m.Vendor, m.Version)
			return nil
		}
	}

	sp, err := spec.Parse(raw, a.Config)
	if err != nil {
		return err
	}
	for _, m := range managed {
		if m.Vendor == sp.Vendor && ((sp.IsExact && (m.Version == sp.Version || strings.HasPrefix(m.Version, sp.Version+"+"))) || (!sp.IsExact && m.Major == sp.Major)) {
			if err := a.Store.Uninstall(m.ID); err != nil {
				return err
			}
			fmt.Fprintf(a.Stdout, "Uninstalled %s@%s\n", m.Vendor, m.Version)
			return nil
		}
	}

	// Explicitly explain if user tried to uninstall an imported or system JDK.
	found, _ := a.Store.FindMatching(sp, a.allSystemJDKs())
	if found != nil && found.Kind != store.KindManaged {
		return fmt.Errorf("refusing to uninstall %s JDK %s@%s (%s): only managed JDKs in %s can be uninstalled",
			found.Kind, found.Vendor, found.Version, found.JavaHome, a.Store.VersionsDir())
	}
	return fmt.Errorf("managed JDK matching %q not found", raw)
}

func (a *App) cmdImport(args []string) error {
	var rawPath, alias string
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--alias":
			if i+1 >= len(args) {
				return errors.New("--alias requires a value")
			}
			i++
			alias = args[i]
		default:
			if strings.HasPrefix(args[i], "-") {
				return fmt.Errorf("unknown flag %q", args[i])
			}
			rawPath = args[i]
		}
	}
	if rawPath == "" {
		return errors.New("usage: jvm import <path-to-jdk> [--alias <name>]")
	}
	jdk, err := a.Store.Import(alias, rawPath)
	if err != nil {
		return err
	}
	fmt.Fprintf(a.Stdout, "Imported %s@%s as %q -> %s\n", jdk.Vendor, jdk.Version, jdk.ID, jdk.JavaHome)
	return nil
}

func (a *App) cmdInit(args []string) error {
	sh := shell.DetectDefaultShell()
	var autoSwitch, apply bool
	var profilePath string

	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--auto":
			autoSwitch = true
		case "--apply":
			apply = true
		case "--profile":
			if i+1 >= len(args) {
				return errors.New("--profile requires a value")
			}
			i++
			profilePath = args[i]
		default:
			if strings.HasPrefix(args[i], "-") {
				return fmt.Errorf("unknown flag %q", args[i])
			}
			parsed, err := shell.ParseShell(args[i])
			if err != nil {
				return err
			}
			sh = parsed
		}
	}

	if apply {
		if err := a.Store.EnsureLayout(); err != nil {
			return err
		}
		target, err := shell.ApplyInit(sh, a.Home, profilePath, autoSwitch)
		if err != nil {
			return err
		}
		fmt.Fprintf(a.Stdout, "Initialized jvm for %s (%s)\n", sh, target)
		return nil
	}

	script, err := shell.InitScript(sh, a.Home, autoSwitch)
	if err != nil {
		return err
	}
	fmt.Fprint(a.Stdout, script)
	return nil
}

func (a *App) cmdDoctor() error {
	fmt.Fprintf(a.Stdout, "JVM Doctor (%s)\n", a.Platform.String())
	fmt.Fprintf(a.Stdout, "  [OK] Home:           %s\n", a.Home)
	fmt.Fprintf(a.Stdout, "  [OK] Default vendor: %s (air-gapped=%v)\n", a.Config.DefaultVendor, a.Config.OfflineMirrorOnly)

	if err := config.Validate(a.Config); err != nil {
		return fmt.Errorf("config validation failed: %w", err)
	}
	fmt.Fprintln(a.Stdout, "  [OK] Config schema:  valid (HTTPS + SHA-256 enforced)")

	def, err := a.Store.ReadDefault()
	if err != nil {
		fmt.Fprintf(a.Stdout, "  [WARN] Default link: %v\n", err)
	} else if def == "" {
		fmt.Fprintln(a.Stdout, "  [INFO] Default link: not set yet (run `jvm install 21`)")
	} else if _, err := platform.ResolveJavaHome(def); err != nil {
		return fmt.Errorf("default link %s points to invalid JDK: %w", def, err)
	} else {
		fmt.Fprintf(a.Stdout, "  [OK] Default link:   %s -> %s\n", a.Store.CurrentLink(), def)
	}

	managed, _ := a.Store.ListManaged()
	imported, _ := a.Store.ListImports()
	system := a.allSystemJDKs()
	fmt.Fprintf(a.Stdout, "  [OK] JDK inventory:  %d managed, %d imported, %d system\n", len(managed), len(imported), len(system))

	if proxy := os.Getenv("HTTPS_PROXY"); proxy != "" {
		fmt.Fprintln(a.Stdout, "  [OK] HTTPS_PROXY:    configured")
	}
	if ca := os.Getenv("JVM_CA_CERT"); ca != "" {
		fmt.Fprintf(a.Stdout, "  [OK] JVM_CA_CERT:    %s\n", ca)
	}
	if os.Getenv("JVM_MIRROR_TOKEN") != "" {
		fmt.Fprintln(a.Stdout, "  [OK] Mirror auth:    JVM_MIRROR_TOKEN set ([REDACTED])")
	} else if a.Download != nil && a.Download.HasNetrc() {
		fmt.Fprintln(a.Stdout, "  [OK] Mirror auth:    .netrc configured ([REDACTED])")
	}
	return nil
}

func (a *App) cmdConfig() error {
	data, err := json.MarshalIndent(a.Config, "", "  ")
	if err != nil {
		return err
	}
	fmt.Fprintln(a.Stdout, string(data))
	return nil
}

func (a *App) cmdVersion() error {
	v := a.Version
	if v == "" {
		v = "dev"
	}
	fmt.Fprintf(a.Stdout, "jvm %s (%s)", v, a.Platform.String())
	if a.Commit != "" {
		fmt.Fprintf(a.Stdout, " commit=%s", a.Commit)
	}
	if a.Date != "" {
		fmt.Fprintf(a.Stdout, " built=%s", a.Date)
	}
	fmt.Fprintln(a.Stdout)
	return nil
}

func (a *App) resolveSpecOrFile(raw string) (spec.Spec, error) {
	if strings.TrimSpace(raw) != "" {
		return spec.Parse(raw, a.Config)
	}
	res, err := spec.ResolveFromDir(a.CWD, a.Config)
	if err != nil {
		return spec.Spec{}, err
	}
	if res == nil {
		return spec.Spec{}, errors.New("no version specified and no .jvmrc or .java-version found")
	}
	return res.Spec, nil
}
