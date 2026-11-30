package main

// The template's worker: one job, "hello". Replace it with your own and keep
// the jobs map in step with the "jobs" of plugin.json.

import (
	"fmt"
	"os"
	"strings"
	"time"
)

const steps = 5

// stepDelay is a var so that a test can run fast.
var stepDelay = 200 * time.Millisecond

var jobs = map[string]Handler{"hello": hello}

// greeting is a pure function: easy to test.
func greeting(name, locale string) string {
	if locale == "ja" {
		return fmt.Sprintf("こんにちは、%s！", name)
	}
	return fmt.Sprintf("Hello, %s!", name)
}

func hello(job *Job) (*Done, error) {
	name := strings.TrimSpace(job.ParamString("name"))
	if name == "" {
		name = "world"
	}
	job.Stage("greet", T("あいさつ", "Greeting"), 1, 2)
	for step := 0; step < steps; step++ {
		if err := job.CheckCancel(); err != nil { // ErrCancelled ends the run: exit 130
			return nil, err
		}
		job.Progress(float64(step)/steps, float64(step)/steps/2)
		job.Log(T(fmt.Sprintf("%d/%d 作業中", step+1, steps), fmt.Sprintf("Working %d/%d", step+1, steps)))
		job.WaitCancel(stepDelay) // a sleep that wakes at the cancel
	}
	if err := job.CheckCancel(); err != nil {
		return nil, err
	}
	job.Stage("write", T("書き出し", "Writing"), 2, 2)
	text := greeting(name, job.Locale) + "\n"
	if err := os.WriteFile(job.OutPath("hello.txt"), []byte(text), 0o644); err != nil {
		return nil, err
	}
	job.Progress(1, 1)
	return &Done{
		Summary:   T("あいさつを書きました: "+name, "Wrote a greeting for "+name),
		Artifacts: []Artifact{{Path: "hello.txt", Kind: "text", Label: T("あいさつ", "Greeting")}},
	}, nil
}

func main() {
	os.Exit(Run(jobs, os.Args[1:], os.Stdin))
}
