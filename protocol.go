// SPDX-License-Identifier: MIT
// Copyright (c) 2026 taguyan

package main

// A minimal Worker Protocol 1 helper (docs/plugins/contract_1.json in the
// Autona repository; the Python SDK autona_plugin.py is the reference).
//
//   <exe> describe               one stdout line: {"type":"describe",...}, exit 0
//   <exe> run <request.json>     events as JSON lines on stdout, then an exit code
//
// Exit codes: 0 done, 2 a failure the user can fix (an error event), 130
// cancelled, 1 anything else. stdin stays open for the whole run: a "cancel"
// line (or stdin closing: Autona is gone) means stop.

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"runtime/debug"
	"sort"
	"strings"
	"sync"
	"time"
)

const protocolVersion = 1

const (
	exitDone      = 0
	exitFailed    = 1
	exitUserError = 2
	exitCancelled = 130
)

// out is where events go (a test swaps it). Autona reads it as UTF-8.
var (
	out          io.Writer = os.Stdout
	outMu        sync.Mutex
	lastTerminal string // the last terminal event written in this run ("" when none)
)

// secretMaskMinLength: a shorter secret is not masked (it would mask too much;
// the Python SDK's rule).
const secretMaskMinLength = 8

// secretValues are the AUTONA_SECRET_* values long enough to mask, longest first.
func secretValues() []string {
	var values []string
	for _, entry := range os.Environ() {
		name, value, ok := strings.Cut(entry, "=")
		if ok && strings.HasPrefix(strings.ToUpper(name), "AUTONA_SECRET_") && len(value) >= secretMaskMinLength {
			values = append(values, value)
		}
	}
	sort.Slice(values, func(i, j int) bool { return len(values[i]) > len(values[j]) })
	return values
}

// jsonEscaped is how a string looks inside a JSON string (no quotes).
func jsonEscaped(text string) string {
	var buf bytes.Buffer
	encoder := json.NewEncoder(&buf)
	encoder.SetEscapeHTML(false)
	_ = encoder.Encode(text)
	quoted := strings.TrimSpace(buf.String())
	return quoted[1 : len(quoted)-1]
}

// mask writes every secret value (plain and JSON-escaped) as ***.
func mask(text string) string {
	for _, value := range secretValues() {
		text = strings.ReplaceAll(text, value, "***")
		text = strings.ReplaceAll(text, jsonEscaped(value), "***")
	}
	return text
}

// diag writes a diagnostic to stderr (Autona keeps it in worker.log), secrets masked.
func diag(format string, args ...any) {
	fmt.Fprint(os.Stderr, mask(fmt.Sprintf(format, args...)))
}

// ErrCancelled is what CheckCancel returns after the host asked to stop.
var ErrCancelled = errors.New("cancelled")

// PluginError is a failure the user can fix: it ends with an error event and
// exit 2. Code matches ^[a-z0-9_]{1,64}$. Message and Hint are a string or a
// map of locale -> string (see T) and must hold no secret.
type PluginError struct {
	Code    string
	Message any
	Hint    any
}

func (e *PluginError) Error() string { return e.Code }

// Artifact is one file a job hands back (Path is relative to out_dir; Kind is
// text, image, file or json).
type Artifact struct {
	Path  string `json:"path"`
	Kind  string `json:"kind"`
	Label any    `json:"label,omitempty"`
}

// Done is what a handler returns on success.
type Done struct {
	Summary   any
	Artifacts []Artifact
}

// Handler runs one job. Return (*Done, nil), a *PluginError, ErrCancelled
// (from CheckCancel) or any other error (exit 1, the message on stderr).
type Handler func(job *Job) (*Done, error)

// T makes a two-language text.
func T(ja, en string) map[string]string {
	return map[string]string{"ja": ja, "en": en}
}

// Input is one input file of request.json.
type Input struct {
	Kind   string `json:"kind"`
	Format int    `json:"format"`
	Path   string `json:"path"`
	Sha256 string `json:"sha256"`
}

// Request is request.json (written by Autona; read only).
type Request struct {
	Protocol int               `json:"protocol"`
	Plugin   string            `json:"plugin"`
	Job      string            `json:"job"`
	RunID    string            `json:"run_id"`
	Trigger  map[string]any    `json:"trigger"`
	Locale   string            `json:"locale"`
	Params   map[string]any    `json:"params"`
	Settings map[string]any    `json:"settings"`
	Inputs   map[string]*Input `json:"inputs"`
	OutDir   string            `json:"out_dir"`
	DataDir  string            `json:"data_dir"`
	Host     map[string]any    `json:"host"`
}

// ReadRequest reads request.json (UTF-8, a BOM accepted).
func ReadRequest(path string) (*Request, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	data = bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF})
	var req Request
	if err := json.Unmarshal(data, &req); err != nil {
		return nil, err
	}
	return &req, nil
}

// Job is a run in progress: the request plus the event and cancel helpers.
type Job struct {
	*Request
	cancel     chan struct{}
	cancelOnce sync.Once
}

func newJob(req *Request) *Job {
	return &Job{Request: req, cancel: make(chan struct{})}
}

// watch reads stdin on a goroutine: a "cancel" line or EOF sets the cancel.
func (j *Job) watch(stdin io.Reader) {
	go func() {
		scanner := bufio.NewScanner(stdin)
		for scanner.Scan() {
			if strings.TrimSpace(scanner.Text()) == "cancel" {
				break
			}
		}
		j.cancelOnce.Do(func() { close(j.cancel) })
	}()
}

// CheckCancel returns ErrCancelled once the host asked to stop. Call it
// between steps.
func (j *Job) CheckCancel() error {
	select {
	case <-j.cancel:
		return ErrCancelled
	default:
		return nil
	}
}

// WaitCancel sleeps up to d, waking at the cancel; true when cancelled.
func (j *Job) WaitCancel(d time.Duration) bool {
	select {
	case <-j.cancel:
		return true
	case <-time.After(d):
		return false
	}
}

// ParamString is a string param ("" when missing or not a string).
func (j *Job) ParamString(key string) string {
	value, _ := j.Params[key].(string)
	return value
}

// InputPath is the absolute path of input key, or "" when it was not filled.
func (j *Job) InputPath(key string) string {
	if item := j.Inputs[key]; item != nil {
		return item.Path
	}
	return ""
}

// Secret is a secret setting's value (environment AUTONA_SECRET_<KEY>).
func (j *Job) Secret(key string) string {
	return os.Getenv("AUTONA_SECRET_" + strings.ToUpper(key))
}

// OutPath is a path inside out_dir.
func (j *Job) OutPath(name string) string {
	return filepath.Join(j.OutDir, name)
}

// Stage starts a stage: index of count (from 1), label a text.
func (j *Job) Stage(stage string, label any, index, count int) {
	event := map[string]any{"type": "stage", "stage": stage, "index": index, "count": count}
	if label != nil {
		event["label"] = label
	}
	emit(event)
}

// Progress reports fraction of the stage and overall (both 0 to 1).
func (j *Job) Progress(fraction, overall float64) {
	j.ProgressDetail("", fraction, overall, math.NaN())
}

// ProgressDetail adds the stage name and eta (seconds). Pass math.NaN() for a
// number you do not know: NaN and the infinities are left out.
func (j *Job) ProgressDetail(stage string, fraction, overall, eta float64) {
	event := map[string]any{"type": "progress"}
	if stage != "" {
		event["stage"] = stage
	}
	for key, value := range map[string]float64{"fraction": fraction, "overall": overall, "eta": eta} {
		if !math.IsNaN(value) && !math.IsInf(value, 0) {
			event[key] = value
		}
	}
	emit(event)
}

// Log is a line the host shows (the latest one only).
func (j *Job) Log(message any) {
	emit(map[string]any{"type": "log", "message": message})
}

// Warning is kept on the run.
func (j *Job) Warning(message any) {
	emit(map[string]any{"type": "warning", "message": message})
}

// emit writes one event as one JSON line, UTF-8, in one write (stdout is not
// buffered in Go, so the line is flushed).
func emit(event map[string]any) {
	var buf bytes.Buffer
	encoder := json.NewEncoder(&buf)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(event); err != nil { // Encode ends the line with \n
		fmt.Fprintf(os.Stderr, "cannot encode an event: %v\n", err)
		return
	}
	line := mask(buf.String())
	outMu.Lock()
	defer outMu.Unlock()
	switch event["type"] {
	case "done", "error", "cancelled":
		lastTerminal = event["type"].(string)
	}
	_, _ = out.Write([]byte(line))
}

func emitDone(done *Done) {
	event := map[string]any{"type": "done"}
	if done != nil {
		if done.Summary != nil {
			event["summary"] = done.Summary
		}
		if len(done.Artifacts) > 0 {
			event["artifacts"] = done.Artifacts
		}
	}
	emit(event)
}

func emitError(failure *PluginError) {
	event := map[string]any{"type": "error", "code": failure.Code, "message": failure.Message}
	if failure.Hint != nil {
		event["hint"] = failure.Hint
	}
	emit(event)
}

// pluginDir is AUTONA_PLUGIN_DIR, else the nearest folder above the exe
// holding plugin.json.
func pluginDir() (string, error) {
	if dir := os.Getenv("AUTONA_PLUGIN_DIR"); dir != "" {
		return dir, nil
	}
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	dir := filepath.Dir(exe)
	for i := 0; i < 4; i++ {
		if _, err := os.Stat(filepath.Join(dir, "plugin.json")); err == nil {
			return dir, nil
		}
		dir = filepath.Dir(dir)
	}
	return "", errors.New("plugin.json not found")
}

// describe answers from plugin.json, so the id and version are never typed twice.
func describe() int {
	dir, err := pluginDir()
	if err != nil {
		diag("describe: %v\n", err)
		return exitFailed
	}
	data, err := os.ReadFile(filepath.Join(dir, "plugin.json"))
	if err != nil {
		diag("describe: %v\n", err)
		return exitFailed
	}
	data = bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF})
	var manifest struct {
		ID      string `json:"id"`
		Version string `json:"version"`
	}
	if err := json.Unmarshal(data, &manifest); err != nil {
		diag("describe: plugin.json: %v\n", err)
		return exitFailed
	}
	emit(map[string]any{"type": "describe", "protocol": []int{protocolVersion},
		"id": manifest.ID, "version": manifest.Version})
	return exitDone
}

// Run is the whole worker: args are os.Args[1:], stdin is os.Stdin. It
// returns the exit code.
func Run(jobs map[string]Handler, args []string, stdin io.Reader) int {
	if len(args) == 1 && args[0] == "describe" {
		return describe()
	}
	if len(args) != 2 || args[0] != "run" {
		fmt.Fprintln(os.Stderr, "usage: <worker> describe | run <request.json>")
		return exitUserError
	}
	req, err := ReadRequest(args[1])
	if err != nil {
		diag("request.json: %v\n", err)
		return exitFailed
	}
	handler, ok := jobs[req.Job]
	if !ok {
		emitError(&PluginError{Code: "unknown_job", Message: "unknown job: " + req.Job})
		return exitUserError
	}
	outMu.Lock()
	lastTerminal = ""
	outMu.Unlock()
	job := newJob(req)
	job.watch(stdin)
	done, err := call(handler, job)
	var failure *PluginError
	switch {
	case err == nil:
		if terminalWritten() == "" {
			emitDone(done)
		}
		return terminalCode(exitDone)
	case errors.Is(err, ErrCancelled):
		if terminalWritten() == "" {
			emit(map[string]any{"type": "cancelled"})
		}
		return terminalCode(exitCancelled)
	case errors.As(err, &failure):
		if terminalWritten() == "" {
			emitError(failure)
		}
		return terminalCode(exitUserError)
	default:
		// Not a failure the user can fix: no terminal event, the message on
		// stderr (masked). Never put a secret in an error message anyway.
		diag("unexpected failure: %v\n", err)
		return exitFailed
	}
}

func terminalWritten() string {
	outMu.Lock()
	defer outMu.Unlock()
	return lastTerminal
}

// terminalCode is the exit code of the terminal event the handler wrote itself
// (as the Python SDK does), else the code of the outcome.
func terminalCode(fallback int) int {
	switch terminalWritten() {
	case "done":
		return exitDone
	case "error":
		return exitUserError
	case "cancelled":
		return exitCancelled
	}
	return fallback
}

// call runs the handler; a panic becomes an error (exit 1) with the stack on
// stderr (masked).
func call(handler Handler, job *Job) (done *Done, err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			diag("panic: %v\n%s\n", recovered, debug.Stack())
			done, err = nil, fmt.Errorf("panic: %v", recovered)
		}
	}()
	return handler(job)
}
