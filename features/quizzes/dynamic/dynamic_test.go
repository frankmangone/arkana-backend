package dynamic

import (
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"testing"
)

func mustSpec(t *testing.T, raw string) Spec {
	t.Helper()
	var s Spec
	if err := json.Unmarshal([]byte(raw), &s); err != nil {
		t.Fatal(err)
	}
	return s
}

func mustCompile(t *testing.T, raw string) *Question {
	t.Helper()
	q, err := Compile(mustSpec(t, raw))
	if err != nil {
		t.Fatal(err)
	}
	return q
}

const modulo = `{
	"params": {"a": {"min": 20, "max": 60, "step": 1}, "n": {"values": [6, 7, 8, 9]}},
	"computed": {"r": "a % n", "q": "floor(a / n)"},
	"constraints": ["r != 0"],
	"example": {"a": 23, "n": 7, "r": 2, "q": 3}
}`

func TestFormulas(t *testing.T) {
	vars := env{}
	for name, v := range map[string]string{"a": "7", "b": "-5", "n": "8", "x": "0.1", "y": "0.2"} {
		r, err := parseDecimal(v)
		if err != nil {
			t.Fatal(err)
		}
		vars[name] = r
	}
	for source, want := range map[string]string{
		"b % n": "3", "-5 % 8": "3", "-a % n": "1", "16 % n": "0",
		"floor(b / 2)": "-3", "floor(a / 2)": "3",
		"x + y": "0.3", "a - b * 2": "17", "(a - b) * 2": "24", "a / n": "0.875",
		"inv(3, 7)": "5", "inv(b, 7)": "4", "pow(2, 10)": "1024", "pow(0.5, 2)": "0.25", "pow(b, 3)": "-125", "pow(a, 0)": "1",
		"round(1 / 3, 2)": "0.33", "round(2.5, 0)": "3", "round(-2.5, 0)": "-3", "round(b / 3, 1)": "-1.7",
		"abs(b)": "5", "min(a, n)": "7", "max(a, n)": "8", "gcd(12, 18)": "6",
	} {
		t.Run(source, func(t *testing.T) {
			e, err := parseExpr(source)
			if err != nil {
				t.Fatal(err)
			}
			v, err := e.number(vars)
			if err != nil {
				t.Fatal(err)
			}
			if got, err := format(v); err != nil || got != want {
				t.Fatalf("got %s (%v), want %s", got, err, want)
			}
		})
	}
}

func TestFormulasRejected(t *testing.T) {
	for _, source := range []string{
		"a // n", "a /* n */", "a ^ n", "a & n", "a << 2", `"a"`, "a.b", "a[0]", "os.Exit(1)",
		"unknown(a)", "inv(a)", "func() {}()", "0x10", "010", "1e3", "a +",
	} {
		if _, err := parseExpr(source); err == nil {
			t.Errorf("%q was accepted", source)
		}
	}
	for _, source := range []string{
		"1 / 0", "5 % 0", "5 % -3", "0.5 % 2", "inv(2, 4)", "inv(0, 7)", "pow(2, 100000)",
		"pow(2, -1)", "pow(2, 0.5)", "round(1, 9)", "1 < 2", "1 + (1 < 2)", "!3",
	} {
		e, err := parseExpr(source)
		if err != nil {
			t.Errorf("%q: %v", source, err)
			continue
		}
		if _, err := e.number(env{}); err == nil {
			t.Errorf("%q was evaluated", source)
		}
	}
}

func TestCompileRejects(t *testing.T) {
	for name, tc := range map[string]struct{ spec, want string }{
		"no params":           {`{"computed": {"r": "1"}}`, "params is required"},
		"missing step":        {`{"params": {"a": {"min": 1, "max": 2}}}`, "min, max and step"},
		"range and values":    {`{"params": {"a": {"min": 1, "values": [1]}}}`, "either values"},
		"zero step":           {`{"params": {"a": {"min": 1, "max": 2, "step": 0}}}`, "positive"},
		"inverted range":      {`{"params": {"a": {"min": 3, "max": 2, "step": 1}}}`, "greater"},
		"unreachable max":     {`{"params": {"a": {"min": 10, "max": 95, "step": 10}}}`, "can't be reached"},
		"huge range":          {`{"params": {"a": {"min": 0, "max": 9999999999, "step": 1}}}`, "too many"},
		"bad name":            {`{"params": {"a-b": {"values": [1]}}}`, "invalid name"},
		"function name":       {`{"params": {"inv": {"values": [1]}}}`, "function"},
		"duplicate name":      {`{"params": {"a": {"values": [1]}}, "computed": {"a": "1"}}`, "both"},
		"unknown name":        {`{"params": {"a": {"values": [1]}}, "computed": {"b": "c"}}`, "unknown name c"},
		"cycle":               {`{"params": {"a": {"values": [1]}}, "computed": {"b": "c", "c": "b"}}`, "depend on each other"},
		"unknown constraint":  {`{"params": {"a": {"values": [1]}}, "constraints": ["z > 1"]}`, "unknown name z"},
		"no example":          {`{"params": {"a": {"values": [1]}}}`, "a is missing"},
		"extra example":       {`{"params": {"a": {"values": [1]}}, "example": {"a": 1, "b": 2}}`, "b is not"},
		"impossible example":  {`{"params": {"a": {"min": 1, "max": 5, "step": 2}}, "example": {"a": 2}}`, "can't be 2"},
		"wrong example":       {`{"params": {"a": {"values": [3]}}, "computed": {"b": "a + 1"}, "example": {"a": 3, "b": 5}}`, "formula gives 4"},
		"constrained example": {`{"params": {"a": {"values": [3]}}, "constraints": ["a > 3"], "example": {"a": 3}}`, "constraints"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := Compile(mustSpec(t, tc.spec))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want it to contain %q", err, tc.want)
			}
		})
	}
}

func TestDraw(t *testing.T) {
	t.Run("respects ranges, constraints and formulas", func(t *testing.T) {
		q := mustCompile(t, modulo)
		seen := map[string]bool{}
		for range 500 {
			v, err := q.Draw()
			if err != nil {
				t.Fatal(err)
			}
			a, _ := strconv.Atoi(v["a"])
			n, _ := strconv.Atoi(v["n"])
			if a < 20 || a > 60 || n < 6 || n > 9 || a%n == 0 {
				t.Fatalf("drew %v", v)
			}
			if v["r"] != strconv.Itoa(a%n) || v["q"] != strconv.Itoa(a/n) {
				t.Fatalf("computed the wrong values: %v", v)
			}
			seen[v["a"]+","+v["n"]] = true
		}
		if len(seen) < 50 {
			t.Fatalf("only %d different combinations in 500 draws", len(seen))
		}
	})

	t.Run("steps are exact and include both ends", func(t *testing.T) {
		q := mustCompile(t, `{"params": {"x": {"min": 0.1, "max": 0.5, "step": 0.1}}, "example": {"x": 0.3}}`)
		seen := map[string]bool{}
		if err := q.Check(func(v Values) error { seen[v["x"]] = true; return nil }); err != nil {
			t.Fatal(err)
		}
		if len(seen) != 5 || !seen["0.1"] || !seen["0.3"] || !seen["0.5"] {
			t.Fatalf("values = %v", seen)
		}
	})

	t.Run("constraints on params run before the formulas they protect", func(t *testing.T) {
		q := mustCompile(t, `{
			"params": {"a": {"min": 1, "max": 14, "step": 1}},
			"computed": {"i": "inv(a, 7)"},
			"constraints": ["a % 7 != 0"],
			"example": {"a": 3, "i": 5}
		}`)
		if err := q.Check(func(Values) error { return nil }); err != nil {
			t.Fatal(err)
		}
	})
}

func TestCheck(t *testing.T) {
	ok := func(Values) error { return nil }

	t.Run("finds the one combination that breaks a formula", func(t *testing.T) {
		q := mustCompile(t, `{"params": {"a": {"min": 0, "max": 500, "step": 1}}, "computed": {"b": "10 / (a - 250) * 0"}, "example": {"a": 0, "b": 0}}`)
		if err := q.Check(ok); err == nil || !strings.Contains(err.Error(), "with a = 250") {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("endless decimals need rounding", func(t *testing.T) {
		q := mustCompile(t, `{"params": {"a": {"values": [2, 3]}}, "computed": {"b": "1 / a"}, "example": {"a": 2, "b": 0.5}}`)
		if err := q.Check(ok); err == nil || !strings.Contains(err.Error(), "use round()") {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("constraints can't rule out nearly everything", func(t *testing.T) {
		q := mustCompile(t, `{"params": {"a": {"min": 1, "max": 100, "step": 1}}, "constraints": ["a == 1"], "example": {"a": 1}}`)
		if err := q.Check(ok); err == nil || !strings.Contains(err.Error(), "1 of 100") {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("samples when there are too many combinations", func(t *testing.T) {
		q := mustCompile(t, `{"params": {"a": {"min": 1, "max": 100000, "step": 1}, "b": {"min": 1, "max": 100000, "step": 1}}, "example": {"a": 1, "b": 1}}`)
		calls := 0
		if err := q.Check(func(Values) error { calls++; return nil }); err != nil || calls != checkLimit {
			t.Fatalf("calls = %d, err = %v", calls, err)
		}
	})
	t.Run("reports what the callback finds", func(t *testing.T) {
		boom := errors.New("boom")
		if err := mustCompile(t, modulo).Check(func(Values) error { return boom }); !errors.Is(err, boom) {
			t.Fatalf("err = %v", err)
		}
	})
}

func TestResolve(t *testing.T) {
	q := mustCompile(t, modulo)
	stored := Values{"a": "25", "n": "7", "r": "4", "q": "3"}
	if got := q.Resolve(stored); got["a"] != "25" {
		t.Fatalf("got %v, want the stored values", got)
	}
	for _, incomplete := range []Values{nil, {"a": "25"}} {
		if got := q.Resolve(incomplete); got["a"] != "23" || got["r"] != "2" {
			t.Fatalf("got %v, want the example", got)
		}
	}
}

func TestRender(t *testing.T) {
	values := Values{"a": "23", "n": "7", "r": "2", "d": "-0.5"}
	if got := RenderText(`$\mathbb{F}_{{{n}}}$: {{a}} mod {{n}}, {{blank1}}`, values); got != `$\mathbb{F}_{7}$: 23 mod 7, {{blank1}}` {
		t.Fatalf("got %s", got)
	}
	got, err := RenderJSON([]byte(`{"value":"{{r}}","tolerance":0,"min":"{{d}}","label":"{{r}}","big":12345678901234567890,"words":["{{r}}"],"n{{a}}":true}`), values)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"big":12345678901234567890,"label":"2","min":-0.5,"n{{a}}":true,"tolerance":0,"value":2,"words":["2"]}`
	if string(got) != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
}
