//go:build !android

package main

import (
	"context"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"

	"github.com/crgimenes/glaze"
	"github.com/crgimenes/glaze/menu"
	"github.com/jcgay/glane/internal/store"
	"github.com/jcgay/glane/internal/web"
)

// AppKit (macOS) and GTK (Linux) only run on the process's main thread.
// Pinning the main goroutine to it here, before main runs, is what keeps
// `glane app` from dying with SIGILL; the other commands don't notice.
func init() { runtime.LockOSThread() }

// cmdApp serves the UI on a free loopback port and shows it in a native
// window; closing the window stops the server.
func cmdApp(args []string) {
	fs := flag.NewFlagSet("app", flag.ExitOnError)
	install := fs.Bool("install", false, "write a desktop launcher (macOS: ~/Applications/Glane.app) instead of opening the window")
	fs.Parse(args)
	if fs.NArg() > 0 {
		fatal(fmt.Errorf("usage: glane app [--install]"))
	}
	if *install {
		cmdInstallLauncher()
		return
	}
	s, err := store.Open(dbPath())
	if err != nil {
		fatal(err)
	}
	defer s.Close()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		fatal(err)
	}
	srv := &http.Server{Handler: web.Handler(s), ReadHeaderTimeout: 10 * time.Second}
	go srv.Serve(l)
	url := "http://" + l.Addr().String() + "/"
	fmt.Printf("glane app serving %s on %s\n", dbPath(), url)

	_ = glaze.SetAppIcon(web.AppIcon()) // unsupported on some platforms: keep the default icon
	w, err := glaze.NewWithOptions(glaze.Options{
		HideUntilLoaded: true,
		OnNewWindow:     openExternal,
	})
	if err != nil {
		hint := "use glane serve"
		if runtime.GOOS == "linux" {
			hint = "on Debian/Ubuntu: apt install libwebkit2gtk-4.1-0, or use glane serve"
		}
		fatal(fmt.Errorf("webview unavailable: %w; %s", err, hint))
	}
	w.SetTitle("glane")
	w.SetSize(1200, 800, glaze.HintNone)
	w.Navigate(url)
	// AppKit only knows Cmd+Q, Cmd+W or Cmd+C/V/X as main-menu key
	// equivalents, and glaze installs no menu. Built before Run with a nil
	// Dispatch, as the package requires; on error, keep going without.
	// macOS only: Windows would draw a bar with an empty Edit menu, Linux
	// would turn Ctrl+Q into an instant quit.
	if runtime.GOOS == "darwin" {
		_, _ = menu.Set([]menu.Item{
			{Title: "glane", Submenu: []menu.Item{
				{Title: "Hide glane", Shortcut: "cmd+h", Selector: "hide:"},
				{Separator: true},
				{Title: "Quit glane", Shortcut: "cmd+q", OnClick: w.Terminate},
			}},
			{Title: "Edit", Submenu: []menu.Item{
				{Title: "Undo", Shortcut: "cmd+z", Selector: "undo:"},
				{Title: "Redo", Shortcut: "cmd+shift+z", Selector: "redo:"},
				{Separator: true},
				{Title: "Cut", Shortcut: "cmd+x", Selector: "cut:"},
				{Title: "Copy", Shortcut: "cmd+c", Selector: "copy:"},
				{Title: "Paste", Shortcut: "cmd+v", Selector: "paste:"},
				{Title: "Select All", Shortcut: "cmd+a", Selector: "selectAll:"},
			}},
			{Title: "Window", Submenu: []menu.Item{
				{Title: "Minimize", Shortcut: "cmd+m", Selector: "performMiniaturize:"},
				{Title: "Close", Shortcut: "cmd+w", Selector: "performClose:"},
			}},
		}, menu.Options{})
	}
	w.Run()
	w.Destroy()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	srv.Shutdown(ctx)
}

// openExternal hands a link the page wants in a new window (target=_blank,
// window.open) to the default browser: the app window only shows glane.
// Only http(s): open and xdg-open would launch a file:// app just as well.
func openExternal(url string) {
	if !strings.HasPrefix(url, "http://") && !strings.HasPrefix(url, "https://") {
		fmt.Fprintf(os.Stderr, "glane: not opening %s: only http(s) links leave the app\n", url)
		return
	}
	opener := "xdg-open"
	if runtime.GOOS == "darwin" {
		opener = "open"
	}
	if err := exec.Command(opener, url).Start(); err != nil {
		fmt.Fprintf(os.Stderr, "glane: open %s: %v\n", url, err)
	}
}
