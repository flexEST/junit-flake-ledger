package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestDemoClassifiesEvidence(t *testing.T) {
	runs, inputs, err := load("examples/runs.json")
	if err != nil {
		t.Fatal(err)
	}
	r := summarize(runs, inputs)
	if r.FlakyTests != 1 || r.MissingObservations != 1 || len(r.Tests) != 3 {
		t.Fatalf("%+v", r)
	}
	byName := map[string]row{}
	for _, test := range r.Tests {
		byName[test.Name] = test
	}
	payment := byName["browser_payment"]
	if len(payment.SameRevision) != 1 || payment.SameRevision[0].PassRun != "linux-1-retry" || len(payment.CrossRevision) != 0 {
		t.Fatal(payment)
	}
	tax := byName["tax_rounding"]
	if len(tax.SameRevision) != 0 || len(tax.CrossRevision) != 1 || tax.CrossRevision[0].FailRevision != "abc123" || tax.CrossRevision[0].PassRevision != "def456" {
		t.Fatal(tax)
	}
	receipt := byName["receipt_pdf"]
	if receipt.Observations[1].Status != "skipped" || receipt.Observations[2].Status != "missing" {
		t.Fatal(receipt)
	}
}

func TestRevisionsAreGroupedEvenWhenInterleavedAndPassComesFirst(t *testing.T) {
	k := key{"class", "test"}
	runs := []runSpec{{ID: "one", Revision: "a"}, {ID: "two", Revision: "b"}, {ID: "three", Revision: "a"}, {ID: "four", Revision: "c"}}
	r := summarize(runs, []map[key]string{{k: "pass"}, {k: "skipped"}, {k: "fail"}, {}})
	e := r.Tests[0].SameRevision
	if len(e) != 1 || e[0].PassRun != "one" || e[0].FailRun != "three" || r.RunDetails[3].Testcases != 0 {
		t.Fatalf("%+v", r)
	}
}

func TestJUnitRejectsDuplicatesAndInvalidXML(t *testing.T) {
	for _, doc := range []string{
		`<testsuites><testsuite><testcase name="a"/><testcase name="a"/></testsuite></testsuites>`,
		`<testsuite><testcase name="a"/></testsuite><testsuite/>`,
		`<notjunit/>`,
		`<testsuite><testcase/></testsuite>`,
		`<testsuite>`,
	} {
		if _, err := readJUnit(strings.NewReader(doc)); err == nil {
			t.Fatal(doc)
		}
	}
}

func TestIdenticalNamesInDifferentClassesAndErrors(t *testing.T) {
	m, err := readJUnit(strings.NewReader(`<testsuites><testsuite><testsuite><testcase classname="a" name="x"/><testcase classname="b" name="x"><error/></testcase></testsuite></testsuite></testsuites>`))
	if err != nil || len(m) != 2 || m[key{"a", "x"}] != "pass" || m[key{"b", "x"}] != "fail" {
		t.Fatal(m, err)
	}
}

func TestPolicyThresholdsRetainJSON(t *testing.T) {
	for _, tc := range []struct {
		args []string
		code int
	}{
		{[]string{"--max-flaky", "1", "--max-missing", "1"}, 0},
		{[]string{"--max-flaky", "0"}, 1},
		{[]string{"--max-missing", "0"}, 1},
		{[]string{"--max-flaky", "-2"}, 2},
	} {
		var out, stderr bytes.Buffer
		code := run(append(tc.args, "examples/runs.json"), &out, &stderr)
		if code != tc.code {
			t.Fatal(code, stderr.String())
		}
		if code < 2 {
			var body report
			if err := json.Unmarshal(out.Bytes(), &body); err != nil || body.Runs != 3 {
				t.Fatal(out.String(), err)
			}
		}
	}
}
