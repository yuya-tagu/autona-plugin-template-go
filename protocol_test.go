package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func captureOut(t *testing.T) *bytes.Buffer {
	t.Helper()
	buf := &bytes.Buffer{}
	previous := out
	out = buf
	t.Cleanup(func() { out = previous })
	return buf
}

func eventsOf(t *testing.T, buf *bytes.Buffer) []map[string]any {
	t.Helper()
	var events []map[string]any
	for _, line := range strings.Split(strings.TrimSpace(buf.String()), "\n") {
		if line == "" {
			continue
		}
		var event map[string]any
		if err := json.Unmarshal([]byte(line), &event); err != nil {
			t.Fatalf("not one JSON object per line: %q: %v", line, err)
		}
		events = append(events, event)
	}
	return events
}

// openStdin is a stdin that stays open (EOF would mean "Autona is gone").
func openStdin(t *testing.T) (io.Reader, io.Writer) {
	t.Helper()
	reader, writer := io.Pipe()
	t.Cleanup(func() { writer.Close() })
	return reader, writer
}

func writeRequest(t *testing.T, job string, params map[string]any) string {
	t.Helper()
	dir := t.TempDir()
	outDir := filepath.Join(dir, "out")
	if err := os.Mkdir(outDir, 0o755); err != nil {
		t.Fatal(err)
	}
	request := map[string]any{
		"protocol": 1, "plugin": "example.hello", "job": job, "run_id": "20261130-120000-a1b2",
		"trigger": map[string]any{"kind": "manual"}, "locale": "en", "params": params,
		"settings": map[string]any{}, "inputs": map[string]any{}, "out_dir": outDir,
		"data_dir": filepath.Join(dir, "data"), "host": map[string]any{"name": "Autona", "version": "2.4.0"},
	}
	data, err := json.Marshal(request)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "request.json")
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestDescribeAnswersFromPluginJSON(t *testing.T) {
	dir := t.TempDir()
	manifest := `{"id": "example.hello", "version": "1.2.3"}`
	if err := os.WriteFile(filepath.Join(dir, "plugin.json"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("AUTONA_PLUGIN_DIR", dir)
	buf := captureOut(t)
	if code := Run(jobs, []string{"describe"}, strings.NewReader("")); code != 0 {
		t.Fatalf("exit %d", code)
	}
	events := eventsOf(t, buf)
	if len(events) != 1 || events[0]["type"] != "describe" || events[0]["id"] != "example.hello" ||
		events[0]["version"] != "1.2.3" {
		t.Fatalf("unexpected describe: %v", events)
	}
	if protocol, ok := events[0]["protocol"].([]any); !ok || len(protocol) != 1 || protocol[0] != float64(1) {
		t.Fatalf("protocol: %v", events[0]["protocol"])
	}
}

func TestHelloEndsDoneWithAnArtifact(t *testing.T) {
	stepDelay = time.Millisecond
	buf := captureOut(t)
	stdin, _ := openStdin(t)
	path := writeRequest(t, "hello", map[string]any{"name": "Autona"})
	if code := Run(jobs, []string{"run", path}, stdin); code != 0 {
		t.Fatalf("exit %d", code)
	}
	events := eventsOf(t, buf)
	last := events[len(events)-1]
	if last["type"] != "done" {
		t.Fatalf("last event: %v", last)
	}
	artifacts := last["artifacts"].([]any)
	if artifacts[0].(map[string]any)["path"] != "hello.txt" {
		t.Fatalf("artifacts: %v", artifacts)
	}
	data, err := os.ReadFile(filepath.Join(filepath.Dir(path), "out", "hello.txt"))
	if err != nil || string(data) != "Hello, Autona!\n" {
		t.Fatalf("hello.txt: %q %v", data, err)
	}
}

func TestACancelLineEndsCancelled(t *testing.T) {
	stepDelay = 50 * time.Millisecond
	buf := captureOut(t)
	stdin, writer := openStdin(t)
	path := writeRequest(t, "hello", nil)
	go func() {
		time.Sleep(100 * time.Millisecond)
		_, _ = writer.Write([]byte("cancel\n"))
	}()
	if code := Run(jobs, []string{"run", path}, stdin); code != 130 {
		t.Fatalf("exit %d", code)
	}
	events := eventsOf(t, buf)
	if events[len(events)-1]["type"] != "cancelled" {
		t.Fatalf("last event: %v", events[len(events)-1])
	}
}

func TestAPluginErrorEndsErrorExit2(t *testing.T) {
	buf := captureOut(t)
	stdin, _ := openStdin(t)
	path := writeRequest(t, "fail", nil)
	failing := map[string]Handler{"fail": func(job *Job) (*Done, error) {
		return nil, &PluginError{Code: "bad_input", Message: T("だめ", "No"), Hint: "fix it"}
	}}
	if code := Run(failing, []string{"run", path}, stdin); code != 2 {
		t.Fatalf("exit %d", code)
	}
	event := eventsOf(t, buf)[0]
	if event["type"] != "error" || event["code"] != "bad_input" || event["hint"] != "fix it" {
		t.Fatalf("event: %v", event)
	}
}

func TestAnyOtherErrorExits1WithoutATerminalEvent(t *testing.T) {
	buf := captureOut(t)
	stdin, _ := openStdin(t)
	path := writeRequest(t, "boom", nil)
	failing := map[string]Handler{"boom": func(job *Job) (*Done, error) {
		return nil, errors.New("boom")
	}}
	if code := Run(failing, []string{"run", path}, stdin); code != 1 {
		t.Fatalf("exit %d", code)
	}
	if buf.Len() != 0 {
		t.Fatalf("unexpected output: %q", buf.String())
	}
}

func TestAnUnknownJobEndsErrorExit2(t *testing.T) {
	buf := captureOut(t)
	stdin, _ := openStdin(t)
	path := writeRequest(t, "nope", nil)
	if code := Run(jobs, []string{"run", path}, stdin); code != 2 {
		t.Fatalf("exit %d", code)
	}
	if event := eventsOf(t, buf)[0]; event["type"] != "error" || event["code"] != "unknown_job" {
		t.Fatalf("event: %v", event)
	}
}

func TestEventsAreNotHTMLEscaped(t *testing.T) {
	buf := captureOut(t)
	emit(map[string]any{"type": "log", "message": "a < b & c"})
	if !strings.Contains(buf.String(), "a < b & c") {
		t.Fatalf("escaped: %q", buf.String())
	}
}

func TestGreeting(t *testing.T) {
	if greeting("x", "ja") != "こんにちは、x！" || greeting("x", "en") != "Hello, x!" {
		t.Fatal("greeting")
	}
}
