package hub

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/kouui/local-review/internal/textutil"
)

func client(timeout time.Duration) *http.Client {
	// Always direct: the server is on loopback, never behind a proxy.
	return &http.Client{Timeout: timeout, Transport: &http.Transport{Proxy: nil}}
}

func baseURL(port int) string { return fmt.Sprintf("http://127.0.0.1:%d", port) }

// Probe asks the server on port what it serves; ok is false when no local-review server answers.
func Probe(port int) (entries []Entry, ok bool) {
	resp, err := client(500 * time.Millisecond).Get(baseURL(port) + "/api/worktrees")
	if err != nil {
		return nil, false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, false
	}
	if err := json.NewDecoder(resp.Body).Decode(&entries); err != nil {
		return nil, false
	}
	return entries, true
}

func post(port int, path string, body any, out any) error {
	data, err := textutil.JSON(body)
	if err != nil {
		return err
	}
	req, err := http.NewRequest("POST", baseURL(port)+path, bytes.NewReader(data))
	if err != nil {
		return err
	}
	req.Header.Set("X-Local-Review", "1")
	req.Header.Set("Content-Type", "application/json")
	resp, err := client(10 * time.Second).Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		var e struct {
			Error string `json:"error"`
		}
		if json.Unmarshal(raw, &e) == nil && e.Error != "" {
			return errors.New(e.Error)
		}
		return fmt.Errorf("%s failed: HTTP %d", path, resp.StatusCode)
	}
	return json.Unmarshal(raw, out)
}

// Attach asks the server on port to serve a worktree and returns its path there (/w/<id>/).
func Attach(port int, spec Spec) (string, error) {
	var out struct {
		URL string `json:"url"`
	}
	if err := post(port, "/api/attach", spec, &out); err != nil {
		return "", err
	}
	return out.URL, nil
}

// Detach asks the server on port to stop serving a worktree. It returns false when no server
// is running or the worktree wasn't attached.
func Detach(port int, root string) (bool, error) {
	if _, ok := Probe(port); !ok {
		return false, nil
	}
	var out struct {
		Removed bool `json:"removed"`
	}
	if err := post(port, "/api/detach", map[string]string{"root": root}, &out); err != nil {
		return false, err
	}
	return out.Removed, nil
}
