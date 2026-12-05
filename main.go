package main

import (
	"encoding/json"
	"encoding/xml"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

type runSpec struct {
	ID       string `json:"id"`
	Revision string `json:"revision"`
	File     string `json:"file"`
}
type outcome struct {
	Run      string `json:"run"`
	Revision string `json:"revision"`
	Status   string `json:"status"`
}
type evidence struct {
	FailRun      string `json:"fail_run"`
	PassRun      string `json:"pass_run"`
	FailRevision string `json:"fail_revision"`
	PassRevision string `json:"pass_revision"`
}
type row struct {
	Class         string       `json:"class"`
	Name          string       `json:"name"`
	Observations  []outcome    `json:"observations"`
	SameRevision  evidenceList `json:"same_revision_mixed"`
	CrossRevision evidenceList `json:"cross_revision_recoveries"`
}
type evidenceList []evidence
type key struct{ Class, Name string }
type runSummary struct {
	ID        string `json:"id"`
	Revision  string `json:"revision"`
	Testcases int    `json:"testcases"`
}
type report struct {
	RunDetails          []runSummary `json:"run_details"`
	Runs                int          `json:"runs"`
	Tests               []row        `json:"tests"`
	FlakyTests          int          `json:"flaky_tests"`
	MissingObservations int          `json:"missing_observations"`
}
type testCase struct {
	Class   string    `xml:"classname,attr"`
	Name    string    `xml:"name,attr"`
	Failure *struct{} `xml:"failure"`
	Error   *struct{} `xml:"error"`
	Skipped *struct{} `xml:"skipped"`
}
type suite struct {
	Cases  []testCase `xml:"testcase"`
	Suites []suite    `xml:"testsuite"`
}

func readJUnit(r io.Reader) (map[key]string, error) {
	d := xml.NewDecoder(r)
	var collection struct {
		XMLName xml.Name
		Cases   []testCase `xml:"testcase"`
		Suites  []suite    `xml:"testsuite"`
	}
	if err := d.Decode(&collection); err != nil {
		return nil, err
	}
	if collection.XMLName.Local != "testsuite" && collection.XMLName.Local != "testsuites" {
		return nil, fmt.Errorf("expected testsuite or testsuites root")
	}
	for {
		token, err := d.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		switch v := token.(type) {
		case xml.CharData:
			if strings.TrimSpace(string(v)) != "" {
				return nil, fmt.Errorf("unexpected trailing content")
			}
		case xml.Comment, xml.ProcInst:
		default:
			return nil, fmt.Errorf("unexpected trailing content")
		}
	}
	result := map[key]string{}
	var walk func(suite) error
	walk = func(s suite) error {
		for _, c := range s.Cases {
			switch {
			case strings.TrimSpace(c.Name) == "":
				return fmt.Errorf("testcase missing name")
			}
			k := key{c.Class, c.Name}
			if _, exists := result[k]; exists {
				return fmt.Errorf("duplicate testcase identity %q / %q", k.Class, k.Name)
			}
			status := "pass"
			if c.Failure != nil || c.Error != nil {
				status = "fail"
			} else if c.Skipped != nil {
				status = "skipped"
			}
			result[k] = status
		}
		for _, child := range s.Suites {
			if err := walk(child); err != nil {
				return err
			}
		}
		return nil
	}
	return result, walk(suite{collection.Cases, collection.Suites})
}

func summarize(runs []runSpec, inputs []map[key]string) report {
	union := map[key]bool{}
	for _, m := range inputs {
		for k := range m {
			union[k] = true
		}
	}
	keys := make([]key, 0, len(union))
	for k := range union {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].Class != keys[j].Class {
			return keys[i].Class < keys[j].Class
		}
		return keys[i].Name < keys[j].Name
	})
	result := report{Runs: len(runs), Tests: []row{}}
	for i, r := range runs {
		result.RunDetails = append(result.RunDetails, runSummary{r.ID, r.Revision, len(inputs[i])})
	}
	for _, k := range keys {
		out := row{Class: k.Class, Name: k.Name, SameRevision: evidenceList{}, CrossRevision: evidenceList{}}
		passes, fails := map[string]outcome{}, map[string]outcome{}
		var revisionOrder []string
		seen := map[string]bool{}
		var previous outcome
		for i, r := range runs {
			status := inputs[i][k]
			if status == "" {
				status = "missing"
				result.MissingObservations++
			}
			observation := outcome{r.ID, r.Revision, status}
			out.Observations = append(out.Observations, observation)
			if status != "pass" && status != "fail" {
				continue
			}
			if !seen[r.Revision] {
				seen[r.Revision] = true
				revisionOrder = append(revisionOrder, r.Revision)
			}
			if status == "pass" {
				if _, found := passes[r.Revision]; !found {
					passes[r.Revision] = observation
				}
				if previous.Status == "fail" && previous.Revision != r.Revision {
					out.CrossRevision = append(out.CrossRevision, pair(previous, observation))
				}
			} else if _, found := fails[r.Revision]; !found {
				fails[r.Revision] = observation
			}
			previous = observation
		}
		for _, revision := range revisionOrder {
			f, fok := fails[revision]
			p, pok := passes[revision]
			if fok && pok {
				out.SameRevision = append(out.SameRevision, pair(f, p))
			}
		}
		if len(out.SameRevision) > 0 {
			result.FlakyTests++
		}
		result.Tests = append(result.Tests, out)
	}
	return result
}
func pair(f, p outcome) evidence { return evidence{f.Run, p.Run, f.Revision, p.Revision} }

func load(path string) ([]runSpec, []map[key]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, nil, err
	}
	defer f.Close()
	d := json.NewDecoder(f)
	d.DisallowUnknownFields()
	var runs []runSpec
	if err := d.Decode(&runs); err != nil {
		return nil, nil, err
	}
	if _, err := d.Token(); err != io.EOF {
		return nil, nil, fmt.Errorf("trailing manifest content")
	}
	if len(runs) == 0 {
		return nil, nil, fmt.Errorf("manifest must list at least one run")
	}
	seen := map[string]bool{}
	var inputs []map[key]string
	for _, r := range runs {
		if strings.TrimSpace(r.ID) == "" || strings.TrimSpace(r.Revision) == "" || strings.TrimSpace(r.File) == "" || seen[r.ID] {
			return nil, nil, fmt.Errorf("missing run fields or duplicate ID: %q", r.ID)
		}
		seen[r.ID] = true
		path := resolve(path, r.File)
		xmlFile, err := os.Open(path)
		if err != nil {
			return nil, nil, fmt.Errorf("run %s: %w", r.ID, err)
		}
		m, err := readJUnit(xmlFile)
		xmlFile.Close()
		if err != nil {
			return nil, nil, fmt.Errorf("run %s: %w", r.ID, err)
		}
		inputs = append(inputs, m)
	}
	return runs, inputs, nil
}

func main() { os.Exit(run(os.Args[1:], os.Stdout, os.Stderr)) }
func run(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("junit-flake-ledger", flag.ContinueOnError)
	flags.SetOutput(stderr)
	maxFlaky := flags.Int("max-flaky", -1, "maximum tests with mixed same-revision evidence (-1 disables)")
	maxMissing := flags.Int("max-missing", -1, "maximum missing test/run pairs (-1 disables)")
	if err := flags.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}
	if flags.NArg() != 1 || *maxFlaky < -1 || *maxMissing < -1 {
		fmt.Fprintln(stderr, "expected [options] manifest.json; thresholds are -1 or nonnegative")
		return 2
	}
	runs, inputs, err := load(flags.Arg(0))
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 2
	}
	res := summarize(runs, inputs)
	enc := json.NewEncoder(stdout)
	enc.SetIndent("", "  ")
	if err := enc.Encode(res); err != nil {
		fmt.Fprintln(stderr, err)
		return 2
	}
	if (*maxFlaky >= 0 && res.FlakyTests > *maxFlaky) || (*maxMissing >= 0 && res.MissingObservations > *maxMissing) {
		return 1
	}
	return 0
}

func resolve(manifest, relative string) string {
	if filepath.IsAbs(relative) {
		return relative
	}
	return filepath.Join(filepath.Dir(manifest), relative)
}
