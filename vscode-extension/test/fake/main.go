// Command fake stands in for distrolab in the extension's tests. It prints JSON
// that the real command printed once, see record.sh.
//
// It appends its arguments to $FAKE_LOG. With $FAKE_ENGINE=down it behaves as if
// Docker did not respond. For a file named slow.c it runs until its standard
// input is closed.
package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

func main() {
	os.Exit(run(os.Args[1:]))
}

func log(entry []string) {
	line, err := json.Marshal(entry)
	if err != nil {
		panic(err)
	}
	f, err := os.OpenFile(os.Getenv("FAKE_LOG"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		panic(err)
	}
	defer f.Close()
	fmt.Fprintf(f, "%s\n", line)
}

func run(args []string) int {
	log(args)
	down := os.Getenv("FAKE_ENGINE") == "down"
	if down {
		fmt.Fprintln(os.Stderr, "distrolab: no working container engine: docker does not respond: Cannot connect to the Docker daemon")
	}
	if down && args[0] != "list" {
		return 3
	}
	last := args[len(args)-1]
	name := args[0] + "-project"
	switch {
	case args[0] == "doctor":
		fmt.Println("ok  engine  docker")
		return 0
	case args[0] == "list":
		name = "list"
	case strings.HasPrefix(last, "./"):
		name = args[0] + "-" + strings.TrimPrefix(last, "./")
	}
	if last == "./slow.c" {
		fmt.Fprintln(os.Stderr, "alpine: building the c image for amd64, once")
		_, _ = io.Copy(io.Discard, os.Stdin)
		log([]string{"stopped"})
		fmt.Fprintln(os.Stderr, "distrolab: interrupted")
		return 130
	}

	self, err := os.Executable()
	if err != nil {
		panic(err)
	}
	data, err := os.ReadFile(filepath.Join(filepath.Dir(self), "..", "recorded", name+".json"))
	if err != nil {
		fmt.Fprintf(os.Stderr, "distrolab: %v\n", err)
		return 2
	}
	var report map[string]any
	if err := json.Unmarshal(data, &report); err != nil {
		panic(err)
	}
	if args[0] != "list" {
		// The project was somewhere else when this was recorded.
		if report["project"], err = os.Getwd(); err != nil {
			panic(err)
		}
	}
	if err := json.NewEncoder(os.Stdout).Encode(report); err != nil {
		panic(err)
	}
	switch {
	case down:
		return 3
	case args[0] == "list" || report["passed"] == true:
		return 0
	}
	return 1
}
