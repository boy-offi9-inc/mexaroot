package main

import (
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/boy-offi9-inc/mexaroot/internal/ui"
	"github.com/boy-offi9-inc/mexaroot/internal/version"
)

type commandInfo struct {
	name    string
	summary string
}

var commands = []commandInfo{
	{"runtimes", "List the runtimes known to the daemon"},
	{"exec", "Run a command in a runtime (--stream: live output, Ctrl-C cancels; --notify: Termux notification on completion)"},
	{"push", "Copy a local file into a runtime"},
	{"pull", "Copy a file from a runtime to this machine"},
	{"shell", "Open an interactive shell, choosing a runtime if none is given"},
	{"attach", "Re-attach to a resumable session after a disconnect"},
	{"sessions", "List resumable sessions on the daemon"},
	{"forward", "Forward a local TCP port to a host reachable from the daemon"},
	{"pair", "Pair with a daemon using a mexaroot://pair URI from its QR or terminal"},
	{"status", "Show the daemon version, capabilities, latency, and runtimes"},
	{"clipboard", "Sync a runtime file with the Termux clipboard (copy: remote → clipboard; paste: clipboard → remote)"},
	{"mcp", "Expose mexaroot as MCP tools over stdio, for AI agents"},
	{"doctor", "Check the connection step by step and suggest fixes"},
	{"completion", "Print a shell completion script for bash, zsh, or fish"},
	{"help", "Show this help"},
}

var examples = []string{
	"mexaroot runtimes",
	"mexaroot exec ubuntu -- uname -a",
	"mexaroot exec --stream ubuntu -- tail -f /var/log/syslog",
	"mexaroot push ubuntu report.pdf /root/report.pdf",
	"mexaroot pull ubuntu /root/report.pdf report.pdf",
	"mexaroot shell",
	"mexaroot pair mexaroot://pair?host=127.0.0.1:8750&secret=…",
	"mexaroot sessions",
	"mexaroot attach 3",
	"mexaroot forward 8080 127.0.0.1 3000",
	"mexaroot clipboard copy ubuntu /root/token.txt",
	"mexaroot status",
	"mexaroot mcp",
	"mexaroot doctor",
	"mexaroot -json runtimes",
	"source <(mexaroot completion bash)",
}

func isCommand(name string) bool {
	for _, command := range commands {
		if command.name == name {
			return true
		}
	}
	return false
}

func commandNames() []string {
	names := make([]string, 0, len(commands))
	for _, command := range commands {
		names = append(names, command.name)
	}
	return names
}

// usageLines documents each subcommand's argv shape for offline `-h` output —
// per-subcommand help must not dial the daemon.
var usageLines = map[string]string{
	"runtimes":   "mexaroot runtimes",
	"exec":       "mexaroot exec [--stream] [--notify] <runtime> [--] <command> [args...]",
	"push":       "mexaroot push <runtime> <local> <remote>",
	"pull":       "mexaroot pull <runtime> <remote> <local>",
	"shell":      "mexaroot shell [runtime]",
	"attach":     "mexaroot attach <session>",
	"sessions":   "mexaroot sessions",
	"forward":    "mexaroot forward <local-port> <host> <port>",
	"pair":       "mexaroot pair <mexaroot://pair URI>",
	"status":     "mexaroot status",
	"clipboard":  "mexaroot clipboard copy|paste <runtime> <path>",
	"mcp":        "mexaroot mcp",
	"doctor":     "mexaroot doctor",
	"completion": "mexaroot completion <bash|zsh|fish>",
}

func wantsHelp(args []string) bool {
	for _, a := range args {
		if a == "-h" || a == "--help" {
			return true
		}
	}
	return false
}

func printCommandHelp(w io.Writer, s ui.Styler, name string) {
	fmt.Fprintln(w)
	fmt.Fprintf(w, "  %s\n\n", s.Section("Usage"))
	if line, ok := usageLines[name]; ok {
		fmt.Fprintf(w, "    %s\n\n", line)
	} else {
		fmt.Fprintf(w, "    %s %s\n\n", s.Bold("mexaroot"), name)
	}
	for _, command := range commands {
		if command.name == name {
			fmt.Fprintf(w, "  %s\n", s.Section("Summary"))
			fmt.Fprintf(w, "    %s\n\n", command.summary)
			break
		}
	}
	fmt.Fprintln(w, "  "+s.Section("Examples"))
	for _, example := range examples {
		if strings.HasPrefix(example, "mexaroot "+name+" ") || example == "mexaroot "+name {
			fmt.Fprintf(w, "    %s %s\n", s.Dim("$"), example)
		}
	}
	fmt.Fprintln(w)
}

func printHelp(w io.Writer, s ui.Styler, fs *flag.FlagSet) {
	fmt.Fprintln(w)
	fmt.Fprint(w, s.Banner("mexaroot", version.VersionString(), "Termux, proot and your PC, bridged"))
	fmt.Fprintln(w)

	fmt.Fprintln(w, "  "+s.Section("Usage"))
	fmt.Fprintf(w, "    %s %s\n\n", s.Bold("mexaroot"), s.Dim("[flags] <command> [arguments]"))

	fmt.Fprintln(w, "  "+s.Section("Commands"))
	commandRows := make([][]ui.Cell, 0, len(commands))
	for _, command := range commands {
		commandRows = append(commandRows, []ui.Cell{
			{Text: command.name, Color: ui.Cyan, Bold: true},
			{Text: command.summary},
		})
	}
	s.Table(w, "    ", nil, commandRows)
	fmt.Fprintln(w)

	fmt.Fprintln(w, "  "+s.Section("Flags"))
	var flagRows [][]ui.Cell
	fs.VisitAll(func(f *flag.Flag) {
		note := ""
		if f.DefValue != "" && f.DefValue != "false" {
			note = "default " + f.DefValue
		}
		flagRows = append(flagRows, []ui.Cell{
			{Text: "-" + f.Name, Color: ui.Yellow},
			{Text: f.Usage},
			{Text: note, Dim: true},
		})
	})
	s.Table(w, "    ", nil, flagRows)
	fmt.Fprintln(w)

	fmt.Fprintln(w, "  "+s.Section("Examples"))
	for _, example := range examples {
		fmt.Fprintf(w, "    %s %s\n", s.Dim("$"), example)
	}
	fmt.Fprintln(w)
}
