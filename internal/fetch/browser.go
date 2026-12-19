package fetch

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	neturl "net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/websocket"
)

// Browser drives a Chrome-compatible browser over the DevTools protocol.
// It opens one tab and loads pages one at a time.
type Browser struct {
	port   int
	cmd    *exec.Cmd
	ws     *websocket.Conn
	nextID int
	mu     sync.Mutex
	origin string // site of the page open in the tab, e.g. "https://www.adidas.jp"
}

type cdpError struct {
	Message string `json:"message"`
}

type cdpMessage struct {
	ID     int             `json:"id"`
	Method string          `json:"method"`
	Result json.RawMessage `json:"result"`
	Error  *cdpError       `json:"error"`
}

// NewBrowser starts the browser with a private profile and connects to a new tab.
// If path is empty, CHROME_PATH and the usual system locations are checked.
func NewBrowser(path, profileDir string) (*Browser, error) {
	bin, err := findBrowser(path)
	if err != nil {
		return nil, err
	}
	profile, err := filepath.Abs(profileDir)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(profile, 0o755); err != nil {
		return nil, err
	}
	port, err := freePort()
	if err != nil {
		return nil, err
	}

	args := []string{
		fmt.Sprintf("--remote-debugging-port=%d", port),
		"--remote-allow-origins=*",
		"--user-data-dir=" + profile,
		"--no-first-run",
		"--no-default-browser-check",
		"--window-size=1280,900",
	}
	if runtime.GOOS == "linux" && os.Geteuid() == 0 {
		args = append(args, "--no-sandbox") // Chrome needs this as root
	}
	args = append(args, "about:blank")

	cmd := exec.Command(bin, args...)
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("start browser: %w", err)
	}

	b := &Browser{port: port, cmd: cmd}
	if err := b.connect(); err != nil {
		b.Close()
		return nil, err
	}
	return b, nil
}

// Load returns the page content for url and the final URL.
// On the same site it fetches inside the tab; otherwise it navigates.
func (b *Browser) Load(url string) ([]byte, string, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	for attempt := 1; attempt <= 4; attempt++ {
		body := ""
		finalURL := url

		if b.origin != "" && sameSite(b.origin, url) {
			text, err := b.fetch(url)
			if err == nil {
				body = text
			} else {
				b.origin = ""
			}
		}
		if body == "" {
			text, final, err := b.openPage(url)
			if err != nil {
				return nil, "", err
			}
			body, finalURL = text, final
		}

		if strings.Contains(body, "security issue") {
			b.origin = ""
			time.Sleep(3 * time.Second)
			continue
		}
		if u, err := neturl.Parse(finalURL); err == nil && u.Host != "" {
			b.origin = u.Scheme + "://" + u.Host
		}
		return []byte(body), finalURL, nil
	}
	return nil, "", ErrBlocked
}

// openPage navigates to url and waits for the real page to load.
func (b *Browser) openPage(url string) (string, string, error) {
	if err := b.navigate(url, 45*time.Second); err != nil {
		return "", "", err
	}
	deadline := time.Now().Add(30 * time.Second)
	last := ""
	for {
		time.Sleep(1500 * time.Millisecond)
		html, err := b.eval("document.documentElement.outerHTML")
		if err != nil {
			return "", "", err
		}
		last = html
		if !strings.Contains(html, "security issue") && strings.Contains(html, "__NEXT_DATA__") {
			finalURL, err := b.eval("location.href")
			if err != nil {
				return "", "", err
			}
			return html, finalURL, nil
		}
		if time.Now().After(deadline) {
			return last, url, nil
		}
	}
}

// fetch loads url from inside the open tab with the tab cookies.
func (b *Browser) fetch(url string) (string, error) {
	quoted, err := json.Marshal(url)
	if err != nil {
		return "", err
	}
	expr := "fetch(" + string(quoted) + ", {credentials: 'include'}).then(function(r) { return r.text() })"
	return b.eval(expr)
}

func sameSite(origin, rawURL string) bool {
	u, err := neturl.Parse(rawURL)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return false
	}
	return origin == u.Scheme+"://"+u.Host
}

// Close stops the browser.
func (b *Browser) Close() error {
	if b.ws != nil {
		_ = b.ws.Close()
	}
	if b.cmd != nil && b.cmd.Process != nil {
		_ = b.cmd.Process.Kill()
		_ = b.cmd.Wait()
	}
	return nil
}

func (b *Browser) connect() error {
	base := fmt.Sprintf("http://127.0.0.1:%d", b.port)
	if err := waitForPort(base + "/json/version"); err != nil {
		return err
	}

	req, err := http.NewRequest(http.MethodPut, base+"/json/new?about:blank", nil)
	if err != nil {
		return err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return fmt.Errorf("open browser tab: %w", err)
	}
	defer resp.Body.Close()

	var target struct {
		WebSocketURL string `json:"webSocketDebuggerUrl"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&target); err != nil {
		return fmt.Errorf("read browser tab: %w", err)
	}
	if target.WebSocketURL == "" {
		return errors.New("browser tab has no websocket URL")
	}

	ws, err := websocket.Dial(target.WebSocketURL, "", "http://localhost/")
	if err != nil {
		return fmt.Errorf("connect browser tab: %w", err)
	}
	b.ws = ws

	return b.call("Page.enable", nil, nil)
}

func (b *Browser) navigate(url string, timeout time.Duration) error {
	b.nextID++
	id := b.nextID
	if err := websocket.JSON.Send(b.ws, map[string]any{
		"id":     id,
		"method": "Page.navigate",
		"params": map[string]any{"url": url},
	}); err != nil {
		return err
	}

	if err := b.ws.SetDeadline(time.Now().Add(timeout)); err != nil {
		return err
	}
	defer b.ws.SetDeadline(time.Time{})

	navDone, loaded := false, false
	for {
		var msg cdpMessage
		if err := websocket.JSON.Receive(b.ws, &msg); err != nil {
			return fmt.Errorf("navigate %s: %w", url, err)
		}
		if msg.ID == id {
			if msg.Error != nil {
				return fmt.Errorf("navigate %s: %s", url, msg.Error.Message)
			}
			var r struct {
				ErrorText string `json:"errorText"`
			}
			_ = json.Unmarshal(msg.Result, &r)
			if r.ErrorText != "" && !strings.Contains(r.ErrorText, "ERR_ABORTED") {
				return fmt.Errorf("navigate %s: %s", url, r.ErrorText)
			}
			navDone = true
		}
		if msg.Method == "Page.loadEventFired" {
			loaded = true
		}
		if navDone && loaded {
			return nil
		}
	}
}

func (b *Browser) call(method string, params any, out any) error {
	b.nextID++
	id := b.nextID
	msg := map[string]any{"id": id, "method": method}
	if params != nil {
		msg["params"] = params
	}
	if err := websocket.JSON.Send(b.ws, msg); err != nil {
		return err
	}

	for {
		var resp cdpMessage
		if err := websocket.JSON.Receive(b.ws, &resp); err != nil {
			return err
		}
		if resp.ID != id {
			continue
		}
		if resp.Error != nil {
			return fmt.Errorf("%s: %s", method, resp.Error.Message)
		}
		if out == nil {
			return nil
		}
		return json.Unmarshal(resp.Result, out)
	}
}

func (b *Browser) eval(expr string) (string, error) {
	var res struct {
		ExceptionDetails *struct {
			Text string `json:"text"`
		} `json:"exceptionDetails"`
		Result struct {
			Value string `json:"value"`
		} `json:"result"`
	}
	err := b.call("Runtime.evaluate", map[string]any{
		"expression":    expr,
		"returnByValue": true,
		"awaitPromise":  true,
	}, &res)
	if err != nil {
		return "", err
	}
	if res.ExceptionDetails != nil {
		return "", fmt.Errorf("page script error: %s", res.ExceptionDetails.Text)
	}
	return res.Result.Value, nil
}

func waitForPort(url string) error {
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		resp, err := http.Get(url)
		if err == nil {
			resp.Body.Close()
			return nil
		}
		time.Sleep(200 * time.Millisecond)
	}
	return errors.New("browser did not start")
}

func freePort() (int, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port, nil
}

var browserNames = []string{
	"google-chrome", "google-chrome-stable", "chromium", "chromium-browser",
	"chrome", "microsoft-edge", "msedge",
}

// findBrowser returns the path of Chrome, Chromium or Edge.
func findBrowser(path string) (string, error) {
	if path == "" {
		path = os.Getenv("CHROME_PATH")
	}
	if path != "" {
		if _, err := os.Stat(path); err != nil {
			return "", fmt.Errorf("browser not found: %s", path)
		}
		return path, nil
	}

	var paths []string
	switch runtime.GOOS {
	case "darwin":
		paths = []string{
			"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
			"/Applications/Chromium.app/Contents/MacOS/Chromium",
			"/Applications/Microsoft Edge.app/Contents/MacOS/Microsoft Edge",
		}
	case "windows":
		local := os.Getenv("LOCALAPPDATA")
		paths = []string{
			filepath.Join(os.Getenv("ProgramFiles"), `Google\Chrome\Application\chrome.exe`),
			filepath.Join(os.Getenv("ProgramFiles(x86)"), `Google\Chrome\Application\chrome.exe`),
			filepath.Join(local, `Google\Chrome\Application\chrome.exe`),
			filepath.Join(os.Getenv("ProgramFiles(x86)"), `Microsoft\Edge\Application\msedge.exe`),
			filepath.Join(os.Getenv("ProgramFiles"), `Microsoft\Edge\Application\msedge.exe`),
		}
	case "linux":
		paths = []string{
			"/usr/bin/google-chrome",
			"/usr/bin/google-chrome-stable",
			"/usr/bin/chromium",
			"/usr/bin/chromium-browser",
			"/snap/bin/chromium",
		}
	}

	for _, p := range paths {
		if p == "" {
			continue
		}
		if _, err := os.Stat(p); err == nil {
			return p, nil
		}
	}
	for _, name := range browserNames {
		if p, err := exec.LookPath(name); err == nil {
			return p, nil
		}
	}
	return "", errors.New("browser not found; install Chrome, Chromium or Edge, or set -browser or CHROME_PATH")
}
