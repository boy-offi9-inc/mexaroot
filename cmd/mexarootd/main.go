package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/boy-offi9-inc/mexaroot/internal/auth"
	"github.com/boy-offi9-inc/mexaroot/internal/keepalive"
	"github.com/boy-offi9-inc/mexaroot/internal/runtimes"
	"github.com/boy-offi9-inc/mexaroot/internal/runtimes/native"
	"github.com/boy-offi9-inc/mexaroot/internal/runtimes/prootdistro"
	"github.com/boy-offi9-inc/mexaroot/internal/runtimes/proroot"

	"golang.org/x/term"

	"github.com/boy-offi9-inc/mexaroot/internal/selftls"
	"github.com/boy-offi9-inc/mexaroot/internal/server"
	"github.com/boy-offi9-inc/mexaroot/internal/ui"
	"github.com/boy-offi9-inc/mexaroot/internal/version"
)

const defaultAddr = "127.0.0.1:8750"

type options struct {
	addr         string
	tokenFile    string
	devicesFile  string
	allowRemote  bool
	forwardAllow string
	noColor      bool
	wakeLock     bool
	auditFile    string
	pair         bool
	pairName     string
	pairCaps     string
	pairAll      bool
	pairTTL      time.Duration
	detachGrace  time.Duration
	tls          bool
	tlsDir       string
	tlsCertFile  string // filled by -tls
	tlsKeyFile   string // filled by -tls
}

// devicesArgvIndex returns the index of the bare "devices" subcommand token,
// skipping flags and their values, or -1 when argv does not invoke it.
func devicesArgvIndex(argv []string) int {
	valued := map[string]bool{
		"addr": true, "token-file": true, "devices": true, "forward-allow": true,
		"pair-name": true, "pair-caps": true, "pair-ttl": true, "tls-dir": true, "audit-log": true,
		"detach-grace": true,
	}
	expectValue := false
	for i, a := range argv {
		if !expectValue && !strings.HasPrefix(a, "-") {
			if a == "devices" {
				return i
			}
			return -1
		}
		expectValue = strings.HasPrefix(a, "-") && valued[strings.TrimLeft(a, "-")]
	}
	return -1
}

func parseOptions(argv []string) (options, error) {
	var opts options
	if idx := devicesArgvIndex(argv); idx >= 0 {
		// Accept both "mexarootd devices …" and flags before the
		// subcommand ("mexarootd -devices x.json devices add n") —
		// hoist the leading flags behind the subcommand so the
		// devices flagset sees them.
		args := append(append([]string{}, argv[idx+1:]...), argv[:idx]...)
		return opts, devicesCommand(args)
	}
	flag.CommandLine.Init("mexarootd", flag.ContinueOnError)
	flag.CommandLine.SetOutput(os.Stderr)
	flag.StringVar(&opts.addr, "addr", defaultAddr, "address to listen on")
	flag.StringVar(&opts.tokenFile, "token-file", "", "path to the pairing token file")
	flag.StringVar(&opts.devicesFile, "devices", "", "path to the per-device token store (enables per-device tokens; off by default)")
	flag.BoolVar(&opts.allowRemote, "allow-non-loopback", false, "permit listening on non-loopback addresses")
	flag.StringVar(&opts.forwardAllow, "forward-allow", "", "comma-separated hosts port forwarding may dial, or * for any (default: loopback only)")
	flag.BoolVar(&opts.noColor, "no-color", false, "disable colored output")
	flag.BoolVar(&opts.wakeLock, "wake-lock", true, "hold a Termux wake lock while running")
	flag.StringVar(&opts.auditFile, "audit-log", "", "append a JSON Lines audit log of connections and executed commands to this file (off by default)")
	flag.BoolVar(&opts.pair, "pair", false, "print a pairing offer (QR + URI) for a new device and start the daemon")
	flag.StringVar(&opts.pairName, "pair-name", "", "device name suggested in the pairing offer (default: the client's choice)")
	flag.StringVar(&opts.pairCaps, "pair-caps", "", "capabilities to grant the paired device: exec, shell, files.read, files.write, forward, files (default: read-only)")
	flag.BoolVar(&opts.pairAll, "pair-all", false, "grant the paired device every capability")
	flag.DurationVar(&opts.pairTTL, "pair-ttl", server.DefaultPairTTL, "how long the pairing offer stays valid")
	flag.DurationVar(&opts.detachGrace, "detach-grace", server.DefaultDetachGrace, "how long a detached shell session survives without a connection before it is closed")
	flag.BoolVar(&opts.tls, "tls", false, "serve TLS (wss) with a persistent self-signed certificate; pair offers carry the pinned fingerprint")
	flag.StringVar(&opts.tlsDir, "tls-dir", "", "directory for the TLS certificate and key (default: next to the token file)")
	printToken := flag.Bool("print-token", false, "print the pairing token and exit")
	installService := flag.Bool("install-service", false, "install a termux-services service and exit")
	uninstallService := flag.Bool("uninstall-service", false, "remove the termux-services service and exit")
	showVersion := flag.Bool("version", false, "print the version and exit")
	if err := flag.CommandLine.Parse(argv); err != nil {
		return opts, err
	}

	var err error
	switch {
	case *showVersion:
		fmt.Println(version.VersionString())
	case *installService:
		err = installServiceCommand(opts)
	case *uninstallService:
		err = uninstallServiceCommand(opts)
	case *printToken:
		err = printTokenCommand(opts)
	default:
		err = serve(opts)
	}
	return opts, err
}

func main() {
	_, err := parseOptions(os.Args[1:])
	if err != nil {
		if !errors.Is(err, flag.ErrHelp) {
			log.Fatalf("mexarootd: %v", err)
		}
		os.Exit(2)
	}
}

// splitAllow parses -forward-allow. Entries are bare hosts; a ":port" suffix
// (including ":*") is stripped with a warning — the wildcard-port form is a
// common typo that would otherwise silently never match and, worse, replace
// the loopback default.
func splitAllow(s string) []string {
	if s == "" {
		return nil
	}
	parts := strings.Split(s, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		if h, _, err := net.SplitHostPort(p); err == nil && h != "" && h != "*" {
			log.Printf("mexarootd: forward-allow entry %q has a port suffix; using host %q (allowlist entries are bare hosts)", p, h)
			p = h
		}
		out = append(out, p)
	}
	return out
}

func loadToken(path string) (string, error) {
	if path == "" {
		defaultPath, err := auth.DefaultPath()
		if err != nil {
			return "", err
		}
		path = defaultPath
	}
	return auth.LoadOrCreate(path)
}

func devicesPath(path string) (string, error) {
	if path != "" {
		return path, nil
	}
	return auth.DefaultDevicesPath()
}

// devicesCommand manages per-device tokens without starting the daemon:
//
//	mexarootd devices add <name> [-capabilities a,b | -all]
//	mexarootd devices set <name> [-capabilities a,b | -all]
//	mexarootd devices list
//	mexarootd devices revoke <name>
//	mexarootd devices rotate <name>
//
// New devices start read-only (they may list runtimes and sessions but run
// nothing) — the ttyd lesson. Grant capabilities explicitly.
func devicesCommand(args []string) error {
	fs := flag.NewFlagSet("mexarootd devices", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	path := fs.String("devices", "", "path to the per-device token store (default: next to the shared token)")
	caps := fs.String("capabilities", "", "comma-separated capabilities to grant: exec, shell, files.read, files.write, forward, files")
	all := fs.Bool("all", false, "grant every capability")
	if err := fs.Parse(flagsFirst(args, map[string]bool{"capabilities": true, "devices": true})); err != nil {
		return err
	}
	store, err := devicesPath(*path)
	if err != nil {
		return err
	}
	if fs.NArg() < 1 {
		return fmt.Errorf("usage: mexarootd devices {add|list|revoke|rotate} [name]")
	}
	s, err := auth.OpenStore(store)
	if err != nil {
		return err
	}
	switch fs.Arg(0) {
	case "add", "set":
		cmd := fs.Arg(0)
		if fs.NArg() != 2 {
			return fmt.Errorf("usage: mexarootd devices %s <name> [-capabilities a,b | -all]", cmd)
		}
		caps, err := parseCapabilities(caps, all)
		if err != nil {
			return err
		}
		if cmd == "add" {
			device, err := s.Create(fs.Arg(1), caps)
			if err != nil {
				return err
			}
			fmt.Printf("device %s created with token:\n%s\n", device.Name, device.Token)
			printCaps(device.Capabilities)
			return nil
		}
		device, err := s.SetCapabilities(fs.Arg(1), caps)
		if err != nil {
			return err
		}
		fmt.Printf("device %s capabilities updated\n", device.Name)
		printCaps(device.Capabilities)
	case "list":
		list, err := s.List()
		if err != nil {
			return err
		}
		if len(list) == 0 {
			fmt.Println("no devices")
			return nil
		}
		for _, d := range list {
			rotated := ""
			if d.RotatedAt != nil {
				rotated = fmt.Sprintf(" (rotated %s)", d.RotatedAt.Format("2006-01-02"))
			}
			fmt.Printf("%s  created %s%s  capabilities: %s\n", d.Name, d.CreatedAt.Format("2006-01-02"), rotated, capsLabel(d.Capabilities))
		}
	case "revoke":
		if fs.NArg() != 2 {
			return fmt.Errorf("usage: mexarootd devices revoke <name>")
		}
		if err := s.Revoke(fs.Arg(1)); err != nil {
			return err
		}
		fmt.Printf("device %s revoked\n", fs.Arg(1))
	case "rotate":
		if fs.NArg() != 2 {
			return fmt.Errorf("usage: mexarootd devices rotate <name>")
		}
		device, err := s.Rotate(fs.Arg(1))
		if err != nil {
			return err
		}
		fmt.Printf("device %s rotated, new token:\n%s\n", device.Name, device.Token)
	default:
		return fmt.Errorf("unknown devices command %q (want add, list, revoke or rotate)", fs.Arg(0))
	}
	return nil
}

// flagsFirst hoists flag tokens ahead of positional arguments so
// "devices add phone -capabilities exec" works — Go's flag package would
// otherwise stop parsing at the first positional.
func flagsFirst(args []string, valued map[string]bool) []string {
	var flags, rest []string
	for i := 0; i < len(args); i++ {
		if strings.HasPrefix(args[i], "-") {
			flags = append(flags, args[i])
			name := strings.TrimLeft(args[i], "-")
			if valued[name] && i+1 < len(args) {
				i++
				flags = append(flags, args[i])
			}
			continue
		}
		rest = append(rest, args[i])
	}
	return append(flags, rest...)
}

func parseCapabilities(caps *string, all *bool) ([]string, error) {
	if all != nil && *all {
		return auth.ExpandCapabilities([]string{auth.GroupAll})
	}
	if caps == nil || *caps == "" {
		// Default: read-only. The device can connect, list runtimes and
		// sessions, and do nothing else — grant explicitly.
		return []string{}, nil
	}
	return auth.ExpandCapabilities(strings.Split(*caps, ","))
}

func capsLabel(caps []string) string {
	if caps == nil {
		return "full (legacy)"
	}
	if len(caps) == 0 {
		return "read-only"
	}
	return strings.Join(caps, ",")
}

func printCaps(caps []string) {
	fmt.Printf("capabilities: %s\n", capsLabel(caps))
}

func printTokenCommand(opts options) error {
	token, err := loadToken(opts.tokenFile)
	if err != nil {
		return err
	}
	fmt.Println(token)
	return nil
}

func register(registry *runtimes.Registry, rt runtimes.Runtime) {
	id := rt.Info().ID
	if err := registry.Register(rt); err != nil {
		log.Printf("skipping runtime %s: %v", id, err)
		return
	}
	log.Printf("registered runtime %s", id)
}

func buildRegistry() (*runtimes.Registry, error) {
	registry := runtimes.NewRegistry()
	if err := registry.Register(native.New()); err != nil {
		return nil, err
	}

	distros, err := prootdistro.Discover(prootdistro.DefaultConfig())
	if err != nil {
		log.Printf("proot-distro discovery failed: %v", err)
		return registry, nil
	}
	for _, rt := range distros {
		register(registry, rt)
	}

	prorootCfg := proroot.DefaultConfig()
	if !proroot.Available(prorootCfg) {
		return registry, nil
	}
	for _, distro := range distros {
		rt, err := proroot.New(distro.Info().ID, prorootCfg)
		if err != nil {
			log.Printf("skipping proroot runtime for %s: %v", distro.Info().ID, err)
			continue
		}
		register(registry, rt)
	}
	return registry, nil
}

func acquireWakeLock(styler ui.Styler) func() {
	lock := keepalive.New()
	switch err := lock.Acquire(); {
	case err == nil:
		fmt.Fprintf(os.Stderr, "  %s wake lock held\n", styler.Paint(ui.Green, "●"))
	case errors.Is(err, keepalive.ErrUnavailable):
		fmt.Fprintf(os.Stderr, "  %s %s\n", styler.Paint(ui.Gray, "○"), styler.Dim("wake lock unavailable (termux-wake-lock not found)"))
	default:
		fmt.Fprintf(os.Stderr, "  %s %s\n", styler.Paint(ui.Yellow, "!"), styler.Dim(err.Error()))
	}
	return func() {
		if err := lock.Release(); err != nil && !errors.Is(err, keepalive.ErrUnavailable) {
			log.Printf("release wake lock: %v", err)
		}
	}
}

func serveContext(opts options, ctx context.Context) error {
	token, tokenErr := loadToken(opts.tokenFile)
	if opts.pair && opts.devicesFile == "" {
		defaultDevices, err := auth.DefaultDevicesPath()
		if err != nil {
			return err
		}
		opts.devicesFile = defaultDevices
	}
	var devices *auth.Store
	var err error
	if opts.devicesFile != "" {
		devices, err = auth.OpenStore(opts.devicesFile)
		if err != nil {
			return err
		}
		// An empty shared token file is valid in device-only mode.
		if errors.Is(tokenErr, auth.ErrEmptyToken) {
			token = ""
			tokenErr = nil
		}
	}
	if tokenErr != nil {
		return tokenErr
	}

	// TLS: a persistent self-signed pair; clients pin the fingerprint that
	// ships inside the pair offer.
	var tlsFP string
	if opts.tls {
		dir := opts.tlsDir
		if dir == "" {
			base, err := auth.DefaultPath()
			if err != nil {
				return err
			}
			dir = filepath.Dir(base)
		}
		certPath, keyPath, fp, err := selftls.Ensure(dir)
		if err != nil {
			return fmt.Errorf("TLS certificate: %w", err)
		}
		tlsFP = fp
		opts.tlsCertFile, opts.tlsKeyFile = certPath, keyPath
	}

	styler := ui.New(os.Stderr, opts.noColor)
	fmt.Fprint(os.Stderr, "\n", styler.Banner("mexarootd", version.VersionString(), "Bridging Termux, proot and your PC"))
	fmt.Fprintln(os.Stderr)

	if opts.wakeLock {
		release := acquireWakeLock(styler)
		defer release()
	}

	registry, err := buildRegistry()
	if err != nil {
		return err
	}

	srv, err := server.New(server.Config{
		Addr:             opts.addr,
		Token:            token,
		Devices:          devices,
		Version:          version.VersionString(),
		Registry:         registry,
		AllowNonLoopback: opts.allowRemote,
		AuditPath:        opts.auditFile,
		ForwardAllow:     splitAllow(opts.forwardAllow),
		DetachGrace:      opts.detachGrace,
		TLSCertFile:      opts.tlsCertFile,
		TLSKeyFile:       opts.tlsKeyFile,
		PairEvent:        pairNotifier(os.Stderr, styler, opts.pair, opts.pairTTL, opts.noColor),
		DeviceEvent:      deviceNotifier(os.Stderr, styler, opts.noColor),
	})
	if err != nil {
		return err
	}

	fmt.Fprintf(os.Stderr, "\n  %s listening on %s\n\n", styler.Paint(ui.Green, "●"), styler.Bold(opts.addr))
	if opts.tlsCertFile != "" {
		fmt.Fprintf(os.Stderr, "  %s TLS enabled, certificate fingerprint %s\n", styler.Paint(ui.Green, "●"), styler.Bold(tlsFP))
	}
	if opts.auditFile != "" {
		fmt.Fprintf(os.Stderr, "  %s audit log at %s\n", styler.Paint(ui.Green, "●"), opts.auditFile)
	}
	if devices != nil {
		fmt.Fprintf(os.Stderr, "  %s per-device tokens from %s\n", styler.Paint(ui.Green, "●"), opts.devicesFile)
	}
	if opts.pair {
		if err := printPairOffer(srv, opts, styler, tlsFP); err != nil {
			return err
		}
	}
	return srv.ListenAndServe(ctx)
}

// pairNotifier returns the server's PairEvent hook: live pairing notices on
// stderr while a -pair daemon waits, plus an expiry timer so the operator
// learns the offer died instead of staring at a stale QR. Inert without
// -pair. The timer fires once, slightly after the TTL, and stays quiet when
// a device already paired.
func pairNotifier(w io.Writer, styler ui.Styler, pairing bool, ttl time.Duration, noColor bool) func(event, name, remoteIP string) {
	if !pairing {
		return nil
	}
	var mu sync.Mutex
	paired := false
	timerArmed := false
	armExpiry := func() {
		mu.Lock()
		if timerArmed {
			mu.Unlock()
			return
		}
		timerArmed = true
		mu.Unlock()
		grace := 2 * time.Second // cover clock/timing slop around the TTL
		time.AfterFunc(ttl+grace, func() {
			mu.Lock()
			defer mu.Unlock()
			if paired {
				return
			}
			fmt.Fprintf(w, "\n  %s pairing offer expired — restart the daemon with -pair to mint a new one\n",
				styler.Paint(ui.Yellow, "✗"))
		})
	}
	armExpiry()
	return func(event, name, remoteIP string) {
		mu.Lock()
		defer mu.Unlock()
		switch event {
		case "paired":
			paired = true
			fmt.Fprintf(w, "\a\n  %s device paired: %s from %s — waiting for it to connect\n",
				styler.Paint(ui.Green, "✓"), styler.Bold(name), styler.Dim(remoteIP))
		case "pair_failed":
			fmt.Fprintf(w, "\n  %s rejected a pairing attempt from %s (bad or expired secret)\n",
				styler.Paint(ui.Yellow, "!"), styler.Dim(remoteIP))
		}
	}
}

// deviceNotifier returns the server's DeviceEvent hook: live notices when a
// paired device actually connects, disconnects, uses a message outside its
// scope, or when a handshake is rejected. Events arrive on the hook's
// goroutine (i.e. inside live connection handlers), so they go through a
// buffered channel drained by a dedicated printer goroutine: the hook can
// never block a connection, and bursts beyond the buffer are dropped rather
// than stalled. Repeats of the same event within repeatWindow are collapsed
// so a port scanner cannot flood the terminal; the count is reported when
// the repeat ends, whether that ends in a repeat, a different event, or
// silence. Active even without -pair because auth warnings matter on every
// daemon.
func deviceNotifier(w io.Writer, styler ui.Styler, noColor bool) func(event, name, remoteIP string) {
	const (
		repeatWindow = 10 * time.Second
		queueSize    = 64
	)
	type event struct{ event, name, remoteIP string }
	queue := make(chan event, queueSize)
	go func() {
		var mu sync.Mutex
		var lastKey string
		var lastTime time.Time
		var suppressed int
		emit := func(line string) {
			fmt.Fprintf(w, "\n  %s\n", line)
		}
		// endRepeat prints the suppressed count when a repeat run ends,
		// however it ends.
		endRepeat := func() {
			if suppressed > 0 {
				emit(styler.Paint(ui.Gray, fmt.Sprintf("(%d identical events suppressed)", suppressed)))
				suppressed = 0
			}
		}
		for ev := range queue {
			mu.Lock()
			key := ev.event + "|" + ev.name + "|" + ev.remoteIP
			now := time.Now()
			if key == lastKey && now.Sub(lastTime) < repeatWindow {
				suppressed++
				mu.Unlock()
				continue
			}
			endRepeat()
			lastKey, lastTime = key, now
			mu.Unlock()
			switch ev.event {
			case "connected":
				emit(styler.Paint(ui.Green, "●") + " " + styler.Bold(ev.name) + " connected from " + styler.Dim(ev.remoteIP))
			case "disconnected":
				emit(styler.Paint(ui.Gray, "○") + " " + ev.name + " disconnected " + styler.Dim(ev.remoteIP))
			case "capability_denied":
				emit(styler.Paint(ui.Red, "✗") + " " + styler.Bold(ev.name) + " used a message outside its capability scope " + styler.Dim(ev.remoteIP))
			case "auth_failed":
				emit(styler.Paint(ui.Yellow, "!") + " rejected a handshake from " + styler.Dim(ev.remoteIP) + " (bad or unknown token)")
			}
		}
	}()
	return func(evType, name, remoteIP string) {
		select {
		case queue <- event{evType, name, remoteIP}:
		default: // queue full: drop rather than block a live connection
		}
	}
}

// printPairOffer renders the pairing offer: a QR block that fits the current
// terminal, the URI highlighted for reading plus a raw single line for
// copy-paste, and a live status note. Scan if you can, paste if you can't.
func printPairOffer(srv *server.Server, opts options, styler ui.Styler, tlsFP string) error {
	caps, err := parsePairCapabilities(opts)
	if err != nil {
		return err
	}
	name := opts.pairName // may be empty; the client names itself on consume
	uri, err := srv.CreatePairOffer(server.NormalizePairHost(opts.addr), name, caps, opts.pairTTL, tlsFP)
	if err != nil {
		return fmt.Errorf("create pairing offer: %w", err)
	}
	width := terminalWidth(os.Stderr)
	fmt.Fprintln(os.Stderr)
	fmt.Fprintln(os.Stderr, styler.Bold("Pairing offer — scan with the device you want to add:"))
	fmt.Fprintln(os.Stderr)
	if qr, ok := ui.RenderQR(uri, width); ok {
		fmt.Fprintln(os.Stderr, qr)
	} else {
		fmt.Fprintf(os.Stderr, "  %s\n", styler.Paint(ui.Yellow, "! QR is too wide for this terminal — use the URI below"))
	}
	fmt.Fprintln(os.Stderr, "  or paste this on the client:")
	fmt.Fprintf(os.Stderr, "\n    %s\n", styler.BoldPaint(ui.Cyan, "mexaroot pair "+uri))
	fmt.Fprintf(os.Stderr, "\n  raw (long-press to copy, no indent):\n\n%s\n", uri)
	fmt.Fprintf(os.Stderr, "\n  %s expires in %s, single use, grants: %s\n", styler.Paint(ui.Green, "●"), opts.pairTTL, capsLabel(caps))
	if candidates := localCandidateAddrs(); len(candidates) > 0 {
		fmt.Fprintf(os.Stderr, "\n  %s\n", styler.Paint(ui.Yellow, "! this offer's host is 127.0.0.1 — only devices on this machine can use it as-is"))
		fmt.Fprintf(os.Stderr, "  for other devices, replace the host with one of this machine's addresses:\n")
		for _, ip := range candidates {
			fmt.Fprintf(os.Stderr, "    %s\n", styler.Dim(ip))
		}
	}
	fmt.Fprintf(os.Stderr, "  %s\n", styler.Dim("waiting for a device to pair... (Ctrl-C to cancel)"))
	return nil
}

// localCandidateAddrs lists the machine's non-loopback IPv4 addresses so a
// remotely-bound daemon can tell the operator what to substitute into the
// 127.0.0.1 offer URI. Capped at 4; empty when only loopback exists.
func localCandidateAddrs() []string {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil
	}
	var out []string
	for _, ifc := range ifaces {
		addrs, err := ifc.Addrs()
		if err != nil {
			continue
		}
		for _, addr := range addrs {
			ipNet, ok := addr.(*net.IPNet)
			if !ok || ipNet.IP.To4() == nil || ipNet.IP.IsLoopback() {
				continue
			}
			out = append(out, ipNet.IP.String())
			if len(out) >= 4 {
				return out
			}
		}
	}
	return out
}

// terminalWidth returns the current terminal's column count, falling back to
// 80 when stderr is not a terminal (redirected output, no TTY) or the size
// cannot be read.
func terminalWidth(f *os.File) int {
	if !ui.IsTerminal(f) {
		return 80
	}
	if w, _, err := term.GetSize(int(f.Fd())); err == nil && w > 0 {
		return w
	}
	return 80
}

func parsePairCapabilities(opts options) ([]string, error) {
	if opts.pairAll {
		return auth.ExpandCapabilities([]string{auth.GroupAll})
	}
	if opts.pairCaps == "" {
		return []string{}, nil // read-only default
	}
	return auth.ExpandCapabilities(strings.Split(opts.pairCaps, ","))
}

func serve(opts options) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	registerStop(stop)
	return serveContext(opts, ctx)
}

// stopServe ends a running daemon. The Windows service handler needs it
// because the service control manager's Stop does not raise a signal.
func stopServe() {
	stopMu.Lock()
	stop := serveStop
	stopMu.Unlock()
	if stop != nil {
		stop()
	}
}

func registerStop(stop context.CancelFunc) {
	stopMu.Lock()
	serveStop = stop
	stopMu.Unlock()
}

var (
	stopMu    sync.Mutex
	serveStop context.CancelFunc
)
