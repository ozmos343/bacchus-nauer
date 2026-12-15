// bacchus is the bacchus-nauer generator cli: validate declarations,
// generate derived artifacts, drift-check them, run editor queries
// (reference implementation), and run conformance fixtures against
// the reference and both drivers.
package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"

	"github.com/ozmos343/bacchus-nauer/internal/decl"
	"github.com/ozmos343/bacchus-nauer/internal/editor"
	"github.com/ozmos343/bacchus-nauer/internal/fixtures"
	"github.com/ozmos343/bacchus-nauer/internal/gen"
)

func main() {
	if len(os.Args) < 2 {
		usage()
	}
	var err error
	switch os.Args[1] {
	case "validate":
		err = cmdValidate(os.Args[2:])
	case "generate":
		err = cmdGenerate(os.Args[2:], false)
	case "check":
		err = cmdGenerate(os.Args[2:], true)
	case "query":
		err = cmdQuery(os.Args[2:])
	case "fixtures":
		err = cmdFixtures(os.Args[2:])
	case "hooks":
		err = cmdHooks(os.Args[2:])
	default:
		usage()
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "bacchus:", err)
		os.Exit(1)
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, `usage:
  bacchus validate <declaration.json>
  bacchus generate <declaration.json> <outdir>
  bacchus check <declaration.json> <outdir>   drift check: regenerate, diff must be empty
  bacchus query <declaration.json>            editor query json on stdin, result json on stdout
  bacchus fixtures <declaration.json> <corpus.json> [--drivers]
  bacchus hooks <declaration.json>            value-grammar hook count vs prims`)
	os.Exit(2)
}

func load(path string) (*decl.Declaration, error) {
	return decl.Load(path)
}

func cmdValidate(args []string) error {
	if len(args) != 1 {
		usage()
	}
	d, err := load(args[0])
	if err != nil {
		return err
	}
	hooks, prims := d.HookCount()
	fmt.Printf("%s %s: declaration ok, hash %s, %d prims, %d slots, %d hooks\n",
		d.Language.Name, d.Language.Version, d.Hash, prims, slotCount(d), hooks)
	return nil
}

func slotCount(d *decl.Declaration) int {
	n := 0
	for _, p := range d.Vocabulary.Prims {
		n += len(p.Slots)
	}
	return n
}

func cmdHooks(args []string) error {
	if len(args) != 1 {
		usage()
	}
	d, err := load(args[0])
	if err != nil {
		return err
	}
	hooks, prims := d.HookCount()
	for _, p := range d.Vocabulary.Prims {
		if p.ValueGrammar != "" {
			fmt.Printf("hook: %s -> %s\n", p.Name, p.ValueGrammar)
		}
	}
	fmt.Printf("%s: %d value-grammar hooks of %d prims\n", d.Language.Name, hooks, prims)
	return nil
}

func cmdGenerate(args []string, check bool) error {
	if len(args) != 2 {
		usage()
	}
	d, err := load(args[0])
	if err != nil {
		return err
	}
	arts, err := gen.Artifacts(d)
	if err != nil {
		return err
	}
	var names []string
	for n := range arts {
		names = append(names, n)
	}
	sort.Strings(names)
	if check {
		var drift []string
		for _, n := range names {
			existing, err := os.ReadFile(filepath.Join(args[1], n))
			if err != nil || string(existing) != arts[n] {
				drift = append(drift, n)
			}
		}
		if len(drift) > 0 {
			return fmt.Errorf("drift in %s: %s (regenerate: bacchus generate %s %s)",
				args[1], strings.Join(drift, ", "), args[0], args[1])
		}
		fmt.Printf("drift check ok: %d artifacts match %s declaration %s\n",
			len(names), d.Language.Name, d.Hash)
		return nil
	}
	if err := os.MkdirAll(args[1], 0o755); err != nil {
		return err
	}
	for _, n := range names {
		if err := os.WriteFile(filepath.Join(args[1], n), []byte(arts[n]), 0o644); err != nil {
			return err
		}
	}
	fmt.Printf("generated %d artifacts for %s %s (hash %s) into %s\n",
		len(names), d.Language.Name, d.Language.Version, d.Hash, args[1])
	return nil
}

func cmdQuery(args []string) error {
	if len(args) != 1 {
		usage()
	}
	d, err := load(args[0])
	if err != nil {
		return err
	}
	raw, err := io.ReadAll(os.Stdin)
	if err != nil {
		return err
	}
	var q map[string]any
	if err := json.Unmarshal(raw, &q); err != nil {
		return err
	}
	out, _ := json.Marshal(editor.Query(d, q))
	fmt.Println(string(out))
	return nil
}

func cmdFixtures(args []string) error {
	drivers := false
	var positional []string
	for _, a := range args {
		if a == "--drivers" {
			drivers = true
		} else {
			positional = append(positional, a)
		}
	}
	if len(positional) != 2 {
		usage()
	}
	d, err := load(positional[0])
	if err != nil {
		return err
	}
	corpus, err := fixtures.Load(positional[1])
	if err != nil {
		return err
	}
	failed := false
	report := func(name string, r fixtures.Result) {
		fmt.Printf("%s: %d passed, %d failed\n", name, r.Passed, r.Failed)
		for _, f := range r.Failures {
			fmt.Println("  FAIL", f)
		}
		if r.Failed > 0 {
			failed = true
		}
	}
	report("go reference", fixtures.Run(corpus, fixtures.GoQuery(d)))
	if drivers {
		lang := d.Language.Name
		py := driverQuery("python3", []string{
			"drivers/python/bacchus_driver.py",
			filepath.Join("generated", lang, "tables.py")})
		report("python driver", fixtures.Run(corpus, py))
		js := driverQuery("node", []string{
			"drivers/js/bacchus-driver.mjs",
			filepath.Join("generated", lang, "tables.mjs")})
		report("js driver", fixtures.Run(corpus, js))
	}
	if failed {
		return fmt.Errorf("fixture failures")
	}
	return nil
}

// driverQuery shells one query per call to a driver cli (json stdin ->
// json stdout): the contract test crosses the real seam.
func driverQuery(bin string, args []string) fixtures.QueryFunc {
	return func(q map[string]any) (map[string]any, error) {
		raw, _ := json.Marshal(q)
		cmd := exec.Command(bin, args...)
		cmd.Stdin = strings.NewReader(string(raw))
		out, err := cmd.Output()
		if err != nil {
			if ee, ok := err.(*exec.ExitError); ok {
				return nil, fmt.Errorf("%s: %s", bin, strings.TrimSpace(string(ee.Stderr)))
			}
			return nil, err
		}
		var res map[string]any
		if err := json.Unmarshal(out, &res); err != nil {
			return nil, fmt.Errorf("%s output: %w", bin, err)
		}
		return res, nil
	}
}
