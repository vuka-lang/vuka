// Command vuka transpiles Vuka source to Go and runs the go command over it.
package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/vuka-lang/vuka/v2/diag"
	"github.com/vuka-lang/vuka/v2/toolchain/buildlock"
	"github.com/vuka-lang/vuka/v2/toolchain/load"
)

const usage = `vuka is Go with overloading and attributes.

Usage:
	vuka new <dir> [module path] [--ui=… --db=… --mail=… --auth=… --frontend=… --yes]
	        start an app: a few questions (or flags), then a project that runs,
	        its tests passing: pages, sign-in, a database with migrations;
	        --lang=python a Python app (vuka new -h)
	vuka add module|service|component|island|page|entity … [--dry-run] [--force]
	        grow the app: a module (model, service, page, migration, test), a
	        service, a component, an island, a page (live, or backed by an
	        island), an orm entity and its migration; vuka add -h for each
	vuka ui init|add|diff|list … [-f] [--dry-run] [--registry url|dir] [--offline]
	        components that are the app's own source: init writes the design
	        tokens into its stylesheet and components/ui/cn.go, add writes
	        components (button, card, dialog, tabs…) beside it from the
	        registry, diff shows how the app's differ from it; vuka ui -h
	vuka ui gallery [--addr host:port] [--out dir] [--css file]
	        every component of the kit in every state, light and dark, served
	        (or written to --out), with the app's stylesheet (--css) over it
	vuka build|run|test|vet|install [go flags] [packages]
	        transpile the module's .vuka files into an overlay and run the go command;
	        build and install link without debug information (-ldflags=-w) and
	        without web's development toolbar (-tags=vuka_release), each added
	        to your own flag; -debug keeps both;
	        vet runs vukavet's checks too (the app's go tool vukavet, else one
	        beside vuka or on PATH, else one it builds; -vettool=… overrides,
	        VUKA_VUKAVET=off for go vet's own);
	        an app on github.com/vuka-lang/web/v2 gets its Tailwind CSS (run keeps it
	        rebuilt, build embeds it; VUKA_TAILWIND=off for none); a Vite project in
	        frontend/ too (run starts its dev server, build runs vite build first;
	        VUKA_FRONTEND=off for none)
	vuka run -watch [-debug] [go flags] [package] [args]
	        run the app and rebuild it when a source changes: the new build
	        replaces it once it compiles, while the old one keeps serving
	        (-debug keeps the debug information watch builds leave out)
	vuka routes [-json]
	        list the folder routes, the pages and endpoints under pages/:
	        method, path, route name, type, file:line and the middleware,
	        guards and layouts over each
	vuka mv [-n] <from> <to>
	        move a folder or page file under pages/ and rewrite the links
	        naming its routes (route(…), web.Route, urls chains) and the
	        imports of its packages; -n prints the plan and writes nothing
	vuka graphql schema [-check file] [-o file] [package]
	        print the GraphQL schema the app serves (web.GraphQL) as SDL;
	        -check compares it with a committed one and fails on a change
	        that breaks clients
	vuka config schema [-o file]
	        print vuka.toml's JSON schema, which editors read from the
	        #:schema line vuka new writes; vuka vet checks the file against it
	vuka build -islands [-watch]
	        build only the islands a module registers (in Go or Vuka) into its
	        frontend's build, for //go:embed: //go:generate go tool vuka build
	        -islands; -watch keeps them built for web.Dev. vuka build-islands
	        is the deprecated name
	vuka gen [-o build]
	        write build/: the module with Go in place of Vuka, for plain go tools
	vuka gen -check [dir | dir/...]
	        fail if a generated file in the source tree is stale; build/ is
	        output and never checked
	vuka gen -inplace [-check] [dir | dir/...]
	        write the generated Go beside each .vuka file instead; -check
	        also fails when one is missing
	vuka gen -clean [dir | dir/...]
	        remove vuka's generated files from the source tree (what -inplace
	        wrote, a deleted source's twin included)
	vuka gen -code-only -overlay-out file [dir | dir/...]
	        the generated Go as a go build -overlay; with packages named, only
	        those and what they import in the module
	vuka eject [-rm] [file.vuka… | dir | dir/...]
	        gen -inplace for the files or packages named; -rm deletes each
	        .vuka file and keeps its Go (x.go) as the source, building with
	        plain go build
	vuka doctor [dir]
	        what the module's islands build with (the in-process esbuild,
	        Vite or Node) and what is missing for one to build; in a Python
	        app, also its Python, the vuka package, the engine and compiler,
	        Tailwind and vuka.toml
	vuka mod tidy [-check] [-e] [-v] [-go=…] [-compat=…]
	        go mod tidy that sees the .vuka sources and the Go vuka generates
	        (plain go mod tidy drops requirements only they use): it tidies a
	        copy of the module and writes back go.mod and go.sum alone;
	        -check fails when they aren't tidy, writing nothing (vuka help mod)
	vuka mod why|vendor|graph|… [args]
	        go mod, seeing the imports of .vuka files too
	vuka explain [-full] file.vuka | file.vuka.html
	        show each Vuka construct in file beside the Go it becomes; a
	        .vuka.html file's Go whole, after the calls of its markup given
	        the render's ctx
	vuka explain E0201
	        explain a diagnostic's code, with an example (vuka build/vet
	        -diag=json print diagnostics as JSON)
	vuka explain client file.vuka.html
	        list everything that keeps the component from @ui.Client, each
	        read or construct at its place with what to do, at once
	vuka ir [-compact] [-components dir] [-islands dir] [-layout] [file.vuka.html] | -kit
	        print the template IR a host build compiles a template to: the
	        JSON an engine renders against a host's state (E0317 and E0318
	        name what template IR v0 can't hold); a component's file, or
	        no file, prints the components directory's declarations;
	        -layout compiles a layout, its {children} the slot the page
	        renders in (E0319); its tags place the islands of -islands's
	        directory, default the nearest islands/ (E0388, E0389)
	vuka css [-o file] [-watch | -minify] [-source glob]… [-not glob]… [stylesheet]
	        build a stylesheet as vuka run and build do a Go app's, for a
	        project the go command doesn't build (a host SDK's): app.css or
	        styles/app.css by default, compiled by the Tailwind CLI when it
	        imports tailwindcss (-source and -not name the files it scans for
	        class names), else copied as it is, into .vuka/tailwind/app.css
	        or -o's file; -watch keeps it rebuilt until interrupted
	vuka islands [-o dir] [-dev | -watch] [-frontend dir] [islands-dir]
	        build a host project's islands as vuka build and vuka run do a
	        Go app's: each component file of islands/ (or the directory
	        named) an island named by its file, bundled into -o's directory
	        (default .vuka/islands) as manifest.json and the chunks under
	        i/, which the engine serves; prints what it built as JSON;
	        -dev builds unminified, -watch keeps it built until stdin closes
	vuka fix [-n] [fixer…]
	        apply the fixers (all by default); -n only says what would change
	vuka fmt [-l] [-w] [-d] [-imports] [paths…]
	        format .vuka files (the current directory by default), as gofmt
	        does Go: print them, write them back (-w), list those that
	        differ (-l) or show the diff (-d); -imports organizes their
	        imports first, as goimports does
	vuka lsp [-gopls path] [-log file] [-shared=false]
	        language server for .vuka files (gopls behind a proxy), over stdio;
	        run as gopls (a link named gopls) it is a drop-in gopls for .go files too
	vuka shim install|status|remove [-dir dir]
	        a go on PATH that sees .vuka files in a vuka app: go test, vet and
	        run are vuka's, go build the overlay alone (no release flags or
	        build/); every other go command, and go outside a vuka app, is
	        the real go; vuka shim -h
	vuka version
	        print this vuka's toolchain set and, in an app, the set its go.mod
	        requires (warning when its vuka, ui and web aren't one set)
	vuka upgrade [-n] [-no-test] [version | main]
	        move the app to a set (the latest by default): go get vuka, ui and
	        web at that version, run the vuka fix rewrites for the releases in
	        between, then vuka vet and vuka test; -n only says what it would do;
	        main moves them (and the orm and tools it requires) to main's commits
	vuka upgrade -self [-n] [version | main]
	        install the command into GOBIN: the newest release's, a release's,
	        or main's built against vuka's main; changes no app

Maintainers:
	vuka release [-yes] [-no-test] [-security] vX.Y.Z
	        release vuka, ui, web and cmd/vuka under one version, from a vuka
	        checkout with ui and web beside it; a dry run unless -yes
`

func main() {
	// Invoked as go (vuka shim install): vuka's build, test, vet and run in
	// a vuka app, else the real go, which runGoShim runs without returning.
	shimmed := invokedAsGo(runtime.GOOS, os.Args[0])
	if shimmed {
		runGoShim(os.Args[1:])
	}
	shimGuard()
	// Invoked as gopls (a link named gopls, for VS Code's go.alternateTools):
	// a drop-in gopls that also knows .vuka files.
	if strings.HasPrefix(filepath.Base(os.Args[0]), "gopls") {
		if err := asGopls(os.Args[1:]); err != nil {
			var exit *exec.ExitError
			if errors.As(err, &exit) {
				os.Exit(exit.ExitCode())
			}
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	if len(os.Args) < 2 {
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
	var err error
	cmd := os.Args[1]
	if interruptsEarly(cmd, os.Args[2:]) {
		interruptible()
	}
	load.CompilerVersion = compilerVersion()
	switch cmd {
	case "build", "run", "test", "vet", "install", "build-islands", "gen", "eject", "explain", "routes", "mv", "graphql", "lsp":
		// For lsp too: the protocol runs over stdin and stdout, and the
		// editor shows a server's stderr in its log.
		warnCompilerAge(os.Stderr)
		warnStaleToolchain(os.Stderr)
	}
	switch cmd {
	case "build", "run", "test", "vet", "install":
		if args, ok := cutIslands(cmd, os.Args[2:]); ok {
			err = buildIslands(args, os.Stdout, os.Stderr)
			break
		}
		go trimCaches(time.Now())
		go trimGoBuildCache(time.Now())
		go sweepTemp(os.TempDir(), time.Now())
		err = runGoAs(cmd, os.Args[2:], os.Stdout, os.Stderr, shimmed)
	case "new":
		err = newProject(os.Args[2:], os.Stdin, os.Stdout)
	case "add":
		err = add(os.Args[2:], os.Stdout)
	case "ui":
		err = uiCmd(os.Args[2:], os.Stdout)
	case "gen":
		err = gen(os.Args[2:], os.Stdout)
	case "routes":
		err = routesCmd(os.Args[2:], os.Stdout, os.Stderr)
	case "mv":
		err = mvCmd(os.Args[2:], os.Stdout, os.Stderr)
	case "graphql":
		err = graphqlCmd(os.Args[2:], os.Stdout, os.Stderr)
	case "config":
		err = configCmd(os.Args[2:], os.Stdout, os.Stderr)
	case "build-islands":
		deprecateBuildIslands(os.Args[2:], os.Stderr)
		err = buildIslands(os.Args[2:], os.Stdout, os.Stderr)
	case "eject":
		err = eject(os.Args[2:], os.Stdout)
	case "lsp":
		go trimCaches(time.Now())
		go trimGoBuildCache(time.Now())
		err = lsp(os.Args[2:])
	case "mod":
		err = mod(os.Args[2:])
	case "explain":
		err = explain(os.Args[2:], os.Stdout)
	case "ir":
		err = irCmd(os.Args[2:], os.Stdout)
	case "css":
		err = cssCmd(os.Args[2:], os.Stderr)
	case "islands":
		err = islandsCmd(os.Args[2:], os.Stdout, os.Stderr)
	case "doctor":
		err = doctor(os.Args[2:], os.Stdout)
	case "fix":
		err = fix(os.Args[2:], os.Stdout)
	case "fmt":
		err = vukaFmt(os.Args[2:], os.Stdout, os.Stderr)
	case "generate":
		err = generateCmd(os.Args[2:], os.Stdout, os.Stderr)
	case "version":
		err = versionCmd(os.Args[2:], os.Stdout, os.Stderr)
	case "upgrade":
		err = upgrade(os.Args[2:], os.Stdout, os.Stderr)
	case "release":
		err = release(os.Args[2:], os.Stdout, os.Stderr)
	case "shim":
		err = shimCmd(os.Args[2:], os.Stdout, os.Stderr)
	case "help", "-h", "-help", "--help":
		if len(os.Args) > 2 && os.Args[2] == "mod" {
			fmt.Print(modUsage)
			break
		}
		fmt.Print(usage)
	default:
		fmt.Fprintf(os.Stderr, "vuka: unknown command %q\n\n%s", cmd, usage)
		os.Exit(2)
	}
	if err != nil {
		os.Exit(exitFor(err))
	}
}

// interruptsEarly reports whether vuka's command ends with an interrupt from
// its first go command on (the compiler's version is one): the commands that
// handle their signals themselves, run -watch and build -islands, are left to.
func interruptsEarly(cmd string, args []string) bool {
	switch cmd {
	case "build", "run", "test", "vet", "install":
	default:
		return false
	}
	if _, ok := cutIslands(cmd, args); ok {
		return false
	}
	if _, watch := cutWatch(args); watch && cmd == "run" {
		return false
	}
	return true
}

// exitFor is the status vuka ends with for the error of its command, which
// it reports unless the command did.
func exitFor(err error) int {
	if n := interrupted.Load(); n != 0 {
		removeTemps()
		return int(n)
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return exitCodeOf(exit)
	}
	var st exitStatus
	if errors.As(err, &st) {
		return int(st)
	}
	printErr(os.Stderr, err)
	return 1
}

// exitStatus ends vuka with a status, having said why already.
type exitStatus int

func (s exitStatus) Error() string { return fmt.Sprintf("exit status %d", int(s)) }

// goCmdUsage is what vuka <cmd> -h prints, before any work is done.
func goCmdUsage(cmd string) string {
	if cmd == "run" {
		return runUsage
	}
	debug := ""
	if cmd == "build" || cmd == "install" {
		cmd += " [-debug]"
		debug = "\nThe binary has no debug information (-ldflags=-w) and no development\ntoolbar (-tags=vuka_release), each added to your own flag. -debug keeps\nboth, for delve or VUKA_ENV=development.\n"
	}
	name, _, _ := strings.Cut(cmd, " ")
	return fmt.Sprintf(`usage: vuka %[1]s [go flags] [packages]

Transpiles the module's Vuka sources into an overlay and runs go %[2]s with
it. The flags and packages are the go command's: go help %[2]s.
%[3]s
vuka -h lists what vuka adds to it.
`, cmd, name, debug)
}

// runGo transpiles every Vuka package in the current module and runs
// `go <cmd> -overlay=…` so the generated files exist only for the compiler.
// vuka build also brings the build/ module up to date.
func runGo(cmd string, args []string, stdout, stderr io.Writer) error {
	return runGoAs(cmd, args, stdout, stderr, false)
}

// runGoAs is runGo; plain, for the go shim's go build, builds with the
// overlay and the generated input the binary embeds (Tailwind's
// stylesheet): the go command's flags as given, and none of vuka build's
// own work (its release flags, static-path check, keep file, frontend
// build, build/ module) — the binary plain go build makes with the
// generated code on disk.
func runGoAs(cmd string, args []string, stdout, stderr io.Writer, plain bool) error {
	plain = plain && cmd == "build"
	args = cutDiagFlag(args)
	if len(args) > 0 && slices.Contains([]string{"-h", "-help", "--help"}, args[0]) {
		fmt.Fprint(stdout, goCmdUsage(cmd))
		return nil
	}
	if cmd == "run" {
		if args, watch := cutWatch(args); watch {
			return runWatch(args, stdout, stderr)
		}
	}
	defer sessionTemp()()
	defer interruptible()()
	signalsOwned.Store(false)
	root, modPath, err := load.ModuleRoot(".")
	if err != nil {
		return err
	}
	if cmd == "vet" {
		// A vuka.toml at odds with its declarations stops the vet: the
		// build reads the same file.
		if ds := load.VetConfig(nil, root, modPath); len(ds) > 0 {
			writeDiags(stderr, ds, colorFor(stderr))
			if slices.ContainsFunc(ds, func(d diag.Diagnostic) bool { return d.Severity == diag.Error }) {
				return exitStatus(1)
			}
		}
	}
	var release []string
	if !plain {
		args, release = releaseFlags(cmd, args)
	}
	dev := append(devFlags(cmd, args, modPath), release...)
	compileFlags = compilerFlags(dev)
	pkgs, err := load.Discover(root, modPath, root, true, nil)
	if err != nil {
		return err
	}
	pa, err := findAssets(root, modPath)
	if err != nil {
		return err
	}
	var vetFailed bool
	var scope *vetScope // nil: the whole module's report
	if cmd == "vet" {
		scope = newVetScope(root, modPath, pkgs, args)
		var ds []diag.Diagnostic
		if pa != nil {
			ds = vetIslands(root, modPath, pa)
			ds = append(ds, vetScripts(root, modPath, pa)...)
		}
		ds = append(ds, routesUnserved(root, modPath, scanRoutes(root, modPath, nil))...)
		ds = append(ds, staticDiags(root, true)...)
		ds = append(ds, vetTokens(root)...)
		ds = append(ds, vetEmbedPages(root)...)
		ds = append(ds, vetForwarding(root)...)
		if ds = scope.warnings(append(ds, vetLivePages(root, pkgs)...)); len(ds) > 0 {
			writeDiags(stderr, ds, colorFor(stderr))
			for _, d := range ds {
				vetFailed = vetFailed || d.Severity == diag.Error
			}
		}
	}
	goArgs := append([]string{cmd}, dev...)
	tmp, err := mkTemp("vuka-")
	if err != nil {
		return err
	}
	defer removeTemp(tmp)
	routes := scanRoutes(root, modPath, nil)
	if pkgs, err = routes.stub(pkgs); err != nil {
		return err
	}
	var gens []load.Generated
	var overlay string
	ro := reportOptions{color: colorFor(stderr), verbose: slices.Contains(args, "-v"), all: cmd == "vet"}
	if len(pkgs) > 0 {
		if gens, overlay, err = cachedTranspile(root)(pkgs, tmp, routes.options(loadOptions(pa))); err != nil {
			in := buildInput{root: root, modPath: modPath, overlay: overlay, gens: gens, imports: pkgImports(pkgs)}
			rep := transpileReport(in, err)
			left := scope.report(rep, in)
			if scope == nil || rep == nil || !rep.empty() {
				err = failedBuild(stderr, rep, err, ro)
				writeLeftOut(stderr, left)
				return err
			}
			// Only packages it wasn't asked about fail: the asked ones,
			// transpiled, are vetted.
			writeLeftOut(stderr, left)
		}
	}
	if cmd == "vet" {
		ds := transpileWarnings(root, gens)
		if _, rep, err := load.RestartKeys(root, modPath, pkgs, gens); err == nil {
			ds = append(ds, restartDiags(rep)...)
		}
		if ds := scope.warnings(ds); len(ds) > 0 {
			writeDiags(stderr, ds, colorFor(stderr))
		}
	} else if ds := buildWarnings(transpileWarnings(root, gens)); len(ds) > 0 {
		writeDiags(stderr, ds, colorFor(stderr))
	}
	if (cmd == "build" && !plain) || cmd == "install" {
		if ds := staticDiags(root, false); len(ds) > 0 {
			writeDiags(stderr, ds, colorFor(stderr))
			if slices.ContainsFunc(ds, func(d diag.Diagnostic) bool { return d.Severity == diag.Error }) {
				return errors.New("a web.Asset path names no static file")
			}
		}
	}
	if gens, overlay, err = routes.apply(gens, overlay, tmp); err != nil {
		return err
	}
	// Hand-written code imports them, so an editor and plain go tools need
	// them current whichever command ran last.
	write := routes.writeUntracked
	if cmd == "run" {
		write = routes.writeFiles
	}
	if _, err := write(); err != nil {
		return err
	}
	var linkMsg string
	if overlay, gens, linkMsg, err = moduleOverlay(nil, root, modPath, tmp, overlay, pkgs, gens, cmd == "test" || cmd == "vet", stderr); err != nil {
		return err
	}
	if cmd == "test" || cmd == "vet" {
		if overlay, gens, err = routeNameTests(root, modPath, tmp, overlay, routes, gens); err != nil {
			return err
		}
	}
	if ((cmd == "build" && !plain) || cmd == "install") && len(pkgs) > 0 {
		syncKeep(root, modPath, pkgs, gens, stderr)
	}
	if linkMsg != "" && (cmd == "run" || (cmd == "build" && !plain) || cmd == "install") {
		fmt.Fprintln(stderr, linkMsg)
	}
	var env []string
	stopTailwind, stopFrontend := func() {}, func() {}
	switch {
	case cmd == "build", cmd == "install":
		// The stylesheet is generated input the binary embeds, so a plain
		// build has it too; the frontend's vite build is vuka build's.
		if !plain {
			if err := buildFrontend(root, stderr); err != nil {
				return err
			}
		}
		css, err := buildTailwind(root, overlay, pa, stderr)
		if err != nil {
			return err
		}
		cfg, err := buildConfig(root, overlay)
		if err != nil {
			return err
		}
		css = append(css, cfg...)
		if len(css) > 0 {
			if overlay, err = addToOverlay(overlay, tmp, css); err != nil {
				return err
			}
			gens = append(gens, css...)
		}
	case cmd == "run":
		if _, stub := stubbing(nil); stub {
			if overlay, err = stubEmbeds(overlay, tmp, frontendEmbeds(nil, root)); err != nil {
				return err
			}
		}
		env = append(env, devDirEnv+"="+tmp)
		var css string
		assets := newDevAssets(root, stderr)
		defer assets.close()
		assets.set(pa)
		env = append(env, assetsEnv+"="+assets.dir())
		css, stopTailwind = devTailwind(root, overlay, stderr, assets)
		defer stopTailwind()
		if css != "" {
			env = append(env, twCSSEnv+"="+css)
		}
		stopFrontend = devFrontend(root, stderr)
		defer stopFrontend()
	}
	if cmd == "build" && !plain && len(pkgs) > 0 {
		if _, err := load.Mirror(root, filepath.Join(root, "build"), gens, false); err != nil {
			return err
		}
	}
	if overlay != "" {
		goArgs = append(goArgs, "-overlay="+overlay)
	}
	if cmd == "vet" && !hasVettool(args) {
		tool, err := vetTool(root, stderr)
		if err != nil {
			return err
		}
		if tool != "" {
			goArgs = append(goArgs, "-vettool="+tool)
		}
	}
	if cmd == "test" || cmd == "vet" {
		done, err := overlayDirs(overlay)
		defer done()
		if err != nil {
			return err
		}
	}
	if cmd != "run" {
		args = goPatterns(root, args)
	}
	c := exec.Command("go", append(goArgs, args...)...)
	c.Env = append(os.Environ(), env...)
	// The overlay names real paths; run go from the real directory, or in a
	// symlinked one (macOS's /tmp is /private/tmp) it finds no files.
	if wd, err := os.Getwd(); err == nil {
		c.Dir = wd
		if real, err := filepath.EvalSymlinks(wd); err == nil {
			c.Dir, c.Env = real, append(c.Env, "PWD="+real)
		}
	}
	r := &respeller{w: stderr, dir: c.Dir, gens: gens}
	c.Stdin, c.Stdout, c.Stderr = os.Stdin, stdout, r
	// The compile errors of the module's packages are reported at their
	// source once the go command is done; go test's stay in its output.
	var blocks *blockWriter
	if cmd != "test" {
		blocks = &blockWriter{next: r, respell: r.respell}
		c.Stderr = blocks
	}
	// A signal stops what vuka started beside the program and goes on to
	// the go command; vuka waits for it to exit, and removes its directories.
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(sig)
	defer buildlock.Hold(root)()
	var signaled atomic.Bool
	if err = c.Start(); err == nil {
		signalsOwned.Store(true)
		go func() {
			for s := range sig {
				signaled.Store(true)
				if cmd == "run" {
					stopTailwind()
				}
				// What go run started stops too, before go itself does and
				// leaves it behind: a terminal's interrupt has reached it
				// already, any other signal hasn't.
				if s != os.Interrupt || !isTerminal(os.Stdin) {
					signalTree(c.Process.Pid, s, false)
				}
				// Windows has no signal to send: its tree ends.
				if c.Process.Signal(s) != nil {
					killTree(c)
				}
				if cmd == "run" {
					stopFrontend()
				}
			}
		}()
		err = c.Wait()
	}
	if blocks != nil && signaled.Load() {
		// Stopped by a signal: what it wrote is the program's, not a
		// build's errors, and the command ends now.
		blocks.flush()
		blocks.dump(stderr)
	} else if blocks != nil {
		blocks.flush()
		blocks.report(stderr, err, buildInput{root: root, modPath: modPath, overlay: overlay, gens: gens, imports: pkgImports(pkgs)}, ro)
	}
	r.flush()
	if err == nil && vetFailed {
		return exitStatus(1)
	}
	return err
}

// cachedTranspile is load.Transpile for the module at root, through a
// session keeping its work in the user's cache directory: a package whose
// inputs are as a run saw them before isn't transpiled again
// (VUKA_CACHE=off: every package is).
func cachedTranspile(root string) func([]*load.Package, string, load.Options) ([]load.Generated, string, error) {
	sess, err := load.NewSession(root)
	if err != nil {
		return load.Transpile
	}
	sess.UseCache("")
	return sess.Transpile
}

// overlayDirs makes the directories of the overlay's files that aren't on
// disk — a bracketed, grouped or private folder's Go name, param_id — for
// the go command's test and vet, which run their tools in a package's
// directory. Another vuka may be using the same directories (the editor's
// language server, a second vuka test): each one this run needs gets a
// mark of its own, a hidden file naming the process, which keeps another
// vuka from removing it as empty (routeTree.goDirs) until done removes the
// mark and then each directory left empty.
func overlayDirs(overlay string) (done func(), err error) {
	mark := inUseMark + strconv.Itoa(os.Getpid()) + "-" + strconv.FormatInt(markSeq.Add(1), 10)
	var marked []string
	made := map[string]bool{}
	done = func() {
		for _, d := range marked {
			os.Remove(filepath.Join(d, mark))
			// os.Remove leaves a directory holding anything: files, or
			// another vuka's mark.
			for p := d; made[p] || goNamed(p); p = filepath.Dir(p) {
				if os.Remove(p) != nil {
					break
				}
			}
		}
	}
	ov, err := readOverlay(overlay)
	if err != nil {
		return done, err
	}
	dirs := map[string]bool{}
	for target, file := range ov {
		if file != "" {
			dirs[filepath.Dir(target)] = true
		}
	}
	for _, dir := range slices.Sorted(maps.Keys(dirs)) {
		if fileExists(dir) && !goNamed(dir) {
			continue
		}
		for p := dir; !fileExists(p); p = filepath.Dir(p) {
			made[p] = true
		}
		// Another vuka's done may remove the directory between the two
		// steps: make it again.
		for try := 0; ; try++ {
			if err := os.MkdirAll(dir, 0o755); err != nil {
				return done, err
			}
			err := os.WriteFile(filepath.Join(dir, mark), nil, 0o644)
			if err == nil {
				break
			}
			if !errors.Is(err, fs.ErrNotExist) || try == 10 {
				return done, err
			}
		}
		marked = append(marked, dir)
	}
	return done, nil
}

// goPatterns are args with each package pattern naming a folder the go
// command sees by its Go name — ./pages/(admin), ./pages/items/[id]/... —
// written with it: ./pages/group_admin, ./pages/items/param_id/....
func goPatterns(root string, args []string) []string {
	root = realPathOf(root)
	out := slices.Clone(args)
	for i, a := range args {
		if !strings.HasPrefix(a, ".") && !filepath.IsAbs(a) || !strings.ContainsAny(a, "[(_") {
			continue
		}
		dir, rest := a, ""
		if d, ok := strings.CutSuffix(a, "/..."); ok {
			dir, rest = d, "/..."
		}
		abs, err := filepath.Abs(dir)
		if err != nil {
			continue
		}
		if real, err := filepath.EvalSymlinks(abs); err == nil {
			abs = real
		}
		if fi, err := os.Stat(abs); err != nil || !fi.IsDir() {
			continue
		}
		g := load.GoDir(root, abs)
		if g == abs {
			continue
		}
		if !filepath.IsAbs(dir) {
			wd, err := os.Getwd()
			if err != nil {
				continue
			}
			if real, err := filepath.EvalSymlinks(wd); err == nil {
				wd = real
			}
			rel, err := filepath.Rel(wd, g)
			if err != nil {
				continue
			}
			g = rel
			if !strings.HasPrefix(g, ".") {
				g = "." + string(filepath.Separator) + g
			}
		}
		out[i] = filepath.ToSlash(g) + rest
	}
	return out
}

// inUseMark starts the name of the file marking a Go-name directory as
// used by a running vuka; the process ID and a count of the process's
// marks follow.
const inUseMark = ".vuka-inuse-"

var markSeq atomic.Int64

// goNamed reports whether dir is, or is below, the Go name of a bracketed,
// grouped or private folder: a directory vuka makes for the go command.
func goNamed(dir string) bool {
	for p := dir; p != filepath.Dir(p); p = filepath.Dir(p) {
		if load.IsGoName(p) {
			return true
		}
	}
	return false
}

// clearStaleMarks removes the marks below dir of vuka processes that have
// exited, so the directories they marked can be tidied.
func clearStaleMarks(dir string) {
	filepath.WalkDir(dir, func(path string, e fs.DirEntry, err error) error {
		if err != nil || e.IsDir() {
			return nil
		}
		if rest, ok := strings.CutPrefix(e.Name(), inUseMark); ok {
			pid, _, _ := strings.Cut(rest, "-")
			if n, err := strconv.Atoi(pid); err != nil || !processAlive(n) {
				os.Remove(path)
			}
		}
		return nil
	})
}

// respeller passes the go command's errors on, with the code they quote in a
// .vuka file spelt as the source spells it (transpile.SourceMap.Message).
type respeller struct {
	w    io.Writer
	dir  string
	gens []load.Generated
	buf  []byte
}

func (r *respeller) Write(p []byte) (int, error) {
	r.buf = append(r.buf, p...)
	for {
		i := bytes.IndexByte(r.buf, '\n')
		if i < 0 {
			return len(p), nil
		}
		line := string(r.buf[:i+1])
		r.buf = r.buf[i+1:]
		if _, err := io.WriteString(r.w, r.respell(line)); err != nil {
			return len(p), err
		}
	}
}

func (r *respeller) flush() {
	if len(r.buf) > 0 {
		io.WriteString(r.w, r.respell(string(r.buf)))
		r.buf = nil
	}
}

// respell rewrites one line of the form path.vuka:line:col: message.
func (r *respeller) respell(line string) string {
	m := vukaErr.FindStringSubmatchIndex(line)
	if m == nil {
		return line
	}
	path, n := line[m[2]:m[3]], 0
	fmt.Sscan(line[m[4]:m[5]], &n)
	if !filepath.IsAbs(path) {
		path = filepath.Join(r.dir, path)
	}
	for _, g := range r.gens {
		if g.Map != nil && sameFile(g.Source, path) {
			return line[:m[6]] + g.Map.Message(n, line[m[6]:m[7]]) + line[m[7]:]
		}
	}
	return line
}

var vukaErr = regexp.MustCompile(`^\s*(\S+\.vuka):(\d+):(?:\d+:)? (.*?)\r?\n?$`)

func sameFile(a, b string) bool {
	if filepath.Clean(a) == filepath.Clean(b) {
		return true
	}
	ra, ok1 := load.RealPath(a)
	rb, ok2 := load.RealPath(b)
	return ok1 && ok2 && ra == rb
}

// gen writes the build/ module: the module with each .vuka file replaced by
// its generated Go, which plain Go tools build. -inplace writes the generated
// files beside the .vuka files instead. With -check it writes nothing and
// fails if a generated file in the source tree is out of date (build/ is the
// build's output, never checked); with -inplace, if one is missing too.
// -code-only leaves out what only serving pages needs (stylesheets,
// scripts, islands, static files), for tools that build the program to run
// something else, such as the ORM's migrations. With -code-only and
// -overlay-out, packages named (dir or dir/...) narrow it to those and what
// they import in the module (genScope).
func gen(args []string, stdout io.Writer) error {
	fs := flag.NewFlagSet("gen", flag.ContinueOnError)
	check := fs.Bool("check", false, "report generated files in the source tree that are stale (and, with -inplace, missing), write nothing")
	inplace := fs.Bool("inplace", false, "write each generated file beside its .vuka file instead of the build module")
	out := fs.String("o", "build", "the build module's directory, relative to the module root")
	codeOnly := fs.Bool("code-only", false, "leave out stylesheets, scripts, islands and static files: for a tool that runs the program without serving pages")
	overlayOut := fs.String("overlay-out", "", "write the generated Go as shadow files beside `file` plus a go build -overlay map in it (paths of the source tree), instead of mirroring the module")
	clean := fs.Bool("clean", false, "remove vuka's generated files from the source tree (what -inplace wrote, a deleted source's twin included); the build module is left alone")
	if err := fs.Parse(args); err != nil {
		return err
	}
	patterns := fs.Args()
	if *clean {
		if *check || *inplace || *overlayOut != "" {
			return errors.New("vuka gen: -clean runs alone")
		}
		return genClean(patterns, stdout)
	}
	if *overlayOut != "" && !*inplace && !*check {
		return genOverlay(*overlayOut, *codeOnly, patterns, stdout)
	}
	if !*inplace && !*check {
		if root, _, err := load.ModuleRoot("."); err == nil && slices.ContainsFunc(patterns, func(p string) bool { return !moduleWide(root, p) }) {
			return errors.New("vuka gen: packages narrow only -overlay-out with -code-only, -inplace and -check")
		}
		return genModule(*out, *codeOnly, stdout)
	}
	if len(patterns) == 0 {
		patterns = []string{"./..."}
	}
	root, files, err := inPlace(patterns, nil, load.Options{})
	if err != nil {
		return err
	}
	// A file at a generated file's path that no generator wrote is
	// someone's source: never overwritten.
	var taken []string
	for _, f := range files {
		if old, err := os.ReadFile(f.Target); err == nil && !generatedSource(old) {
			rel, _ := filepath.Rel(root, f.Target)
			taken = append(taken, filepath.ToSlash(rel))
		}
	}
	if len(taken) > 0 {
		return fmt.Errorf("vuka gen: %s: not generated, and vuka writes its generated Go there; rename it", strings.Join(taken, ", "))
	}
	stale := 0
	for _, f := range files {
		old, err := os.ReadFile(f.Target)
		if err == nil && bytes.Equal(old, f.Src) || err != nil && !*inplace {
			continue
		}
		rel, _ := filepath.Rel(root, f.Target)
		if *check {
			fmt.Fprintln(stdout, "stale:", rel)
			stale++
			continue
		}
		if err := os.MkdirAll(filepath.Dir(f.Target), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(f.Target, f.Src, 0o644); err != nil {
			return err
		}
		fmt.Fprintln(stdout, "wrote", rel)
	}
	if stale > 0 {
		return fmt.Errorf("%d generated file(s) out of date; run vuka gen -inplace", stale)
	}
	return nil
}

// generatedSource reports whether src is generated Go: a line before its
// package clause reads // Code generated … DO NOT EDIT.
func generatedSource(src []byte) bool {
	head, _, _ := bytes.Cut(src, []byte("\npackage "))
	return generatedLine.Match(head)
}

var generatedLine = regexp.MustCompile(`(?m)^// Code generated .* DO NOT EDIT\.$`)

// genClean removes vuka's generated .go files from the source tree: every
// file opening with the generated-by-vuka header under the packages
// patterns name (the module when none). A twin whose .vuka source is gone
// goes too — the header, not the sources, decides. Nested modules (the
// build mirror among them) are left alone.
func genClean(patterns []string, stdout io.Writer) error {
	root, _, err := load.ModuleRoot(".")
	if err != nil {
		return err
	}
	if len(patterns) == 0 {
		patterns = []string{"./..."}
	}
	header := []byte("// Code generated by vuka")
	removed := 0
	for _, p := range patterns {
		dir, recursive := strings.CutSuffix(p, "/...")
		if dir == "" {
			dir = "."
		}
		if dir, err = filepath.Abs(dir); err != nil {
			return err
		}
		err := filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				name := d.Name()
				if path != dir && (strings.HasPrefix(name, ".") || name == "node_modules" || !recursive ||
					path != root && fileExists(filepath.Join(path, "go.mod"))) {
					return filepath.SkipDir
				}
				return nil
			}
			if !strings.HasSuffix(d.Name(), ".go") {
				return nil
			}
			head := make([]byte, len(header))
			f, err := os.Open(path)
			if err != nil {
				return err
			}
			n, _ := io.ReadFull(f, head)
			f.Close()
			if n < len(header) || !bytes.Equal(head, header) {
				return nil
			}
			if err := os.Remove(path); err != nil {
				return err
			}
			rel, _ := filepath.Rel(root, path)
			fmt.Fprintln(stdout, "removed", filepath.ToSlash(rel))
			removed++
			return nil
		})
		if err != nil {
			return err
		}
	}
	if removed == 0 {
		fmt.Fprintln(stdout, "no generated files in the source tree")
	}
	return nil
}

// inPlace transpiles the packages patterns name (dir or dir/...) and
// returns the files vuka gen -inplace writes for them: each generated file
// beside its source, line directives naming it by its base name, plus the
// link files when the patterns cover the module. Extra packages (dirs of
// single files eject names) are transpiled too, their files left to the
// caller to pick.
func inPlace(patterns, extra []string, lo load.Options) (string, []load.Generated, error) {
	root, modPath, err := load.ModuleRoot(".")
	if err != nil {
		return "", nil, err
	}
	var roots []*load.Package
	asked, dirs := map[string]bool{}, map[string]bool{}
	for _, p := range append(slices.Clip(patterns), extra...) {
		dir, recursive := strings.CutSuffix(p, "/...")
		if dir == "" || dir == "." && recursive {
			dir = "."
		}
		dir, err := filepath.Abs(dir)
		if err != nil {
			return "", nil, err
		}
		found, err := load.Discover(root, modPath, dir, recursive, nil)
		if err != nil {
			return "", nil, err
		}
		for _, p := range found {
			if !asked[p.ImportPath] {
				asked[p.ImportPath], dirs[p.BuildDir()] = true, true
				roots = append(roots, p)
			}
		}
	}
	// What they import is transpiled too, through the module's Go packages,
	// and every page package with what it imports: the route check is the
	// module's, from their facts, whatever Go is on disk beside them.
	all, err := load.Discover(root, modPath, root, true, nil)
	if err != nil {
		return "", nil, err
	}
	all = append(slices.DeleteFunc(all, func(p *load.Package) bool { return asked[p.ImportPath] }), roots...)
	routes := scanRoutes(root, modPath, nil)
	need := slices.Clone(roots)
	for _, p := range all {
		if !asked[p.ImportPath] && routes.pagePackage(p.ImportPath) {
			need = append(need, p)
		}
	}
	pkgs := load.Closure(all, need)
	if !slices.ContainsFunc(patterns, func(p string) bool { return moduleWide(root, p) }) {
		routes.tidyOnly(func(dir string) bool {
			return slices.ContainsFunc(patterns, func(p string) bool { return inPattern(dir, p) })
		})
	}
	tmp, err := mkTemp("vuka-")
	if err != nil {
		return "", nil, err
	}
	defer os.RemoveAll(tmp)
	pa, err := findAssets(root, modPath)
	if err != nil {
		return "", nil, err
	}
	if pkgs, err = routes.stub(pkgs); err != nil {
		return "", nil, err
	}
	files, overlay, err := load.Transpile(pkgs, tmp, routes.options(loadOptions(pa)))
	if err != nil {
		return "", nil, err
	}
	if files, overlay, err = routes.apply(files, overlay, tmp); err != nil {
		return "", nil, err
	}
	routeFiles := routes.files()
	// The link files need the whole module's declarer packages, so they are
	// written (and checked) only when the gen covers the module; a narrower
	// gen leaves them as they are.
	var links []load.Generated
	if slices.ContainsFunc(patterns, func(p string) bool { return moduleWide(root, p) }) {
		if links, _, err = load.AutoLink(root, modPath, pkgs, files); err != nil {
			return "", nil, err
		}
		restart, _, err := load.RestartKeys(root, modPath, pkgs, files)
		if err != nil {
			return "", nil, err
		}
		links = append(links, restart...)
	}
	css, err := buildTailwind(root, overlay, pa, os.Stderr)
	if err != nil {
		return "", nil, err
	}
	fields, err := ormMissing(root, overlay, files, true, true)
	if err != nil {
		return "", nil, fmt.Errorf("the models' typed fields: %w", err)
	}
	calls := newGens(files, goCallAdapters(nil, root))
	files = slices.DeleteFunc(files, func(g load.Generated) bool {
		return !dirs[filepath.Dir(g.Target)] || slices.ContainsFunc(routeFiles, func(r load.Generated) bool { return r.Target == g.Target })
	})
	for _, g := range append(append(append(append(links, css...), fields...), calls...), routeFiles...) {
		if slices.ContainsFunc(patterns, func(p string) bool { return inPattern(filepath.Dir(g.Target), p) }) {
			files = append(files, g)
		}
	}
	for i := range files {
		files[i].Src = relativeLines(files[i].Src, filepath.Dir(files[i].Source), filepath.Dir(files[i].Target))
		if strings.HasSuffix(files[i].Source, ".vuka") {
			files[i].Src = arrange(files[i].Src)
		}
	}
	return root, files, nil
}

// moduleWide reports whether a package pattern of vuka gen -inplace covers
// the whole module: recursive from its root.
func moduleWide(root, pattern string) bool {
	base, recursive := strings.CutSuffix(pattern, "/...")
	if !recursive {
		return false
	}
	if base == "" {
		base = "."
	}
	abs, err := filepath.Abs(base)
	if err != nil {
		return false
	}
	return realPathOf(abs) == realPathOf(root)
}

// inPattern reports whether dir is matched by a package pattern of vuka gen
// -inplace (a directory, or dir/... for the tree below it).
func inPattern(dir, pattern string) bool {
	base, recursive := strings.CutSuffix(pattern, "/...")
	if base == "" {
		base = "."
	}
	abs, err := filepath.Abs(base)
	if err != nil {
		return false
	}
	abs, dir = realPathOf(abs), realPathOf(dir)
	return dir == abs || recursive && strings.HasPrefix(dir, abs+string(filepath.Separator))
}

func realPathOf(p string) string {
	if r, ok := load.RealPath(p); ok {
		return r
	}
	// A path not on disk, a [id] folder's Go directory: its parent's.
	if parent := filepath.Dir(p); parent != p && filepath.IsAbs(p) {
		return filepath.Join(realPathOf(parent), filepath.Base(p))
	}
	return p
}

// relativeLines makes the line directives of a file generated in target
// for a source in dir name the source relative to target: by its base name
// beside it, ../[id]/x.vuka for a parameter folder's (whose Go is in param_id).
// The compiler reads a relative name against the directive's own
// directory, and a committed file then doesn't carry the path of the
// checkout it was generated in.
func relativeLines(src []byte, dir, target string) []byte {
	prefix := filepath.ToSlash(dir) + "/"
	to := ""
	if rel, err := filepath.Rel(target, dir); err == nil && rel != "." {
		to = filepath.ToSlash(rel) + "/"
	}
	src = bytes.ReplaceAll(src, []byte("//line "+prefix), []byte("//line "+to))
	return bytes.ReplaceAll(src, []byte("/*line "+prefix), []byte("/*line "+to))
}

// genScope says a gen was narrowed to the packages it was asked for and what
// they import: how many of the module's packages with Vuka source it
// transpiled. The zero value is the whole module.
type genScope struct{ pkgs, of int }

func (s genScope) narrowed() bool { return s.of > 0 }

// genGens is the module's generated Go: the transpiled files, the route
// tables and the main packages' link files; with !codeOnly, the stylesheets
// too. With codeOnly and patterns (dir or dir/...), only the packages they
// name and what those import in the module are transpiled, and neither the
// route tables nor the link files are made: the pages and urls packages stay
// the stubs the transpile uses, which a tool that runs no pages never calls.
// A selection reaching a package main (its link file) or a page package (the
// tables rename and stub it) is the whole module.
func genGens(codeOnly bool, patterns []string) (root string, gens []load.Generated, scope genScope, err error) {
	root, modPath, err := load.ModuleRoot(".")
	if err != nil {
		return "", nil, scope, err
	}
	pkgs, err := load.Discover(root, modPath, root, true, nil)
	if err != nil {
		return "", nil, scope, err
	}
	tmp, err := mkTemp("vuka-")
	if err != nil {
		return "", nil, scope, err
	}
	defer os.RemoveAll(tmp)
	pa, err := findAssets(root, modPath)
	if err != nil {
		return "", nil, scope, err
	}
	routes := scanRoutes(root, modPath, nil)
	if pkgs, err = routes.stub(pkgs); err != nil {
		return "", nil, scope, err
	}
	if codeOnly && len(patterns) > 0 {
		if sel, ok := narrowTo(root, modPath, pkgs, routes, patterns); ok {
			scope = genScope{len(sel), len(pkgs)}
			gens, _, err = cachedTranspile(root)(sel, tmp, loadOptions(pa))
			return root, gens, scope, err
		}
	}
	gens, overlay, err := cachedTranspile(root)(pkgs, tmp, routes.options(loadOptions(pa)))
	if err != nil {
		return "", nil, scope, err
	}
	if gens, overlay, err = routes.apply(gens, overlay, tmp); err != nil {
		return "", nil, scope, err
	}
	links, _, err := load.AutoLink(root, modPath, pkgs, gens)
	if err != nil {
		return "", nil, scope, err
	}
	gens = append(gens, links...)
	if !codeOnly {
		css, err := buildTailwind(root, overlay, pa, os.Stderr)
		if err != nil {
			return "", nil, scope, err
		}
		gens = append(gens, css...)
	}
	return root, gens, scope, nil
}

// narrowTo is the packages of all (stubbed for the route tables) the patterns
// name and what they import in the module, through its Go packages as well,
// in all's order; ok is false when the selection needs what only the whole
// module makes.
func narrowTo(root, modPath string, all []*load.Package, routes routeTrees, patterns []string) (sel []*load.Package, ok bool) {
	var imports []string
	for _, pat := range patterns {
		for _, p := range all {
			if inPattern(p.Dir, pat) {
				imports = append(imports, p.ImportPath)
			}
		}
		imports = append(imports, goImports(root, modPath, pat)...)
	}
	start := &load.Package{ImportPath: modPath + "/vuka-gen-selection", Imports: imports}
	sel = slices.DeleteFunc(load.Closure(append(slices.Clip(all), start), []*load.Package{start}), func(p *load.Package) bool { return p == start })
	for _, p := range sel {
		if p.Name == "main" || slices.ContainsFunc(routes, func(t *routeTree) bool { return pageBound(t, p) }) {
			return nil, false
		}
	}
	return sel, true
}

// pageBound reports whether p is a page package of t: a directory below
// pages/ other than urls, or in a mounted root, none of whose folders is
// private.
func pageBound(t *routeTree, p *load.Package) bool {
	for _, m := range t.mounts {
		if rel, err := filepath.Rel(realPathOf(m.dir), realPathOf(p.Dir)); err == nil && (rel == "." || !strings.HasPrefix(rel, "..")) {
			return !slices.ContainsFunc(strings.Split(filepath.ToSlash(rel), "/"), func(seg string) bool { return strings.HasPrefix(seg, "_") })
		}
	}
	rel, err := filepath.Rel(realPathOf(t.pages), realPathOf(p.Dir))
	if err != nil || rel == "." || rel == urlsDirName || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return false
	}
	return !slices.ContainsFunc(strings.Split(filepath.ToSlash(rel), "/"), func(seg string) bool { return strings.HasPrefix(seg, "_") })
}

// goImports is the import paths of the directories a package pattern covers
// that are plain Go names: a Go package of the module the pattern names can
// import Vuka packages, which the selection then holds. A folder the go
// command names differently (a [id] or private one) is left to the Vuka
// packages found.
func goImports(root, modPath, pattern string) []string {
	base, recursive := strings.CutSuffix(pattern, "/...")
	if base == "" {
		base = "."
	}
	abs, err := filepath.Abs(base)
	if err != nil {
		return nil
	}
	abs, root = realPathOf(abs), realPathOf(root)
	var out []string
	filepath.WalkDir(abs, func(path string, d fs.DirEntry, err error) error {
		if err != nil || !d.IsDir() {
			return nil
		}
		if path != abs {
			name := d.Name()
			if !recursive || strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_") || strings.ContainsAny(name, "[(") || name == "testdata" || name == "node_modules" || name == "vendor" {
				return filepath.SkipDir
			}
			if _, err := os.Stat(filepath.Join(path, "go.mod")); err == nil {
				return filepath.SkipDir
			}
		}
		if rel, err := filepath.Rel(root, path); err == nil && !strings.HasPrefix(rel, "..") {
			if rel == "." {
				out = append(out, modPath)
			} else {
				out = append(out, modPath+"/"+filepath.ToSlash(rel))
			}
		}
		return nil
	})
	return out
}

func genModule(out string, codeOnly bool, stdout io.Writer) error {
	root, gens, _, err := genGens(codeOnly, nil)
	if err != nil {
		return err
	}
	if !filepath.IsAbs(out) {
		out = filepath.Join(root, out)
	}
	res, err := load.Mirror(root, out, gens, false)
	if err != nil {
		return err
	}
	rel, _ := filepath.Rel(root, out)
	fmt.Fprintf(stdout, "%s: %d written, %d removed\n", rel, len(res.Written), len(res.Removed))
	return nil
}

// genOverlay writes what genModule would mirror as a go build -overlay: the
// generated files as shadow files in a directory beside file (<file>.d) and,
// in file, the map from each file's place in the source tree to its shadow.
// Nothing is copied, so a build with it runs at the module's own path, as
// vuka run, test and vet do, and shares their compiled packages. When
// patterns narrowed it, the line it prints says how many packages.
func genOverlay(file string, codeOnly bool, patterns []string, stdout io.Writer) error {
	_, gens, scope, err := genGens(codeOnly, patterns)
	if err != nil {
		return err
	}
	file, err = filepath.Abs(file)
	if err != nil {
		return err
	}
	dir := file + ".d"
	if err := os.RemoveAll(dir); err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	ov := struct{ Replace map[string]string }{map[string]string{}}
	for i, g := range gens {
		shadow := filepath.Join(dir, fmt.Sprintf("%d_%s", i, filepath.Base(g.Target)))
		if err := os.WriteFile(shadow, g.Src, 0o644); err != nil {
			return err
		}
		ov.Replace[g.Target] = shadow
	}
	data, err := json.Marshal(ov)
	if err != nil {
		return err
	}
	if err := os.WriteFile(file, data, 0o644); err != nil {
		return err
	}
	if scope.narrowed() {
		fmt.Fprintf(stdout, "%s: %d files (%d of %d packages)\n", file, len(gens), scope.pkgs, scope.of)
		return nil
	}
	fmt.Fprintf(stdout, "%s: %d files\n", file, len(gens))
	return nil
}
