// Package dynamic draws the numbers of a dynamic question: one whose
// prompt, content and answer key contain {{name}} placeholders, filled in
// with new values for every quiz attempt.
//
// A Spec holds the author's rules. Compile validates it, Draw picks one
// set of values at random, and RenderText/RenderJSON fill them in. All
// the arithmetic is exact (math/big.Rat), so 0.1 + 0.2 is 0.3.
package dynamic

import (
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"math/rand/v2"
	"regexp"
	"sort"
)

const (
	// maxDecimals is the most decimals a value can have. Anything longer
	// (or endless, like 1/3) has to be rounded explicitly by the author.
	maxDecimals = 6
	// maxParamCount bounds how many values a single param can take.
	maxParamCount = 1_000_000_000
	// checkLimit is how many random combinations Check tries, to keep
	// publishing fast. Questions with fewer combinations get all of them.
	checkLimit = 200
	// minAcceptance is the share of combinations that must satisfy the
	// constraints, which makes running out of maxDraws practically
	// impossible (0.95^1000 is about 5e-23).
	minAcceptance = 0.05
	maxDraws      = 1000
)

var ErrNoDraw = errors.New("no combination satisfied the constraints")

var namePattern = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9_]*$`)

// Param is either a range (Min, Max and Step) or a list of Values.
type Param struct {
	Min    *json.Number  `json:"min,omitempty"`
	Max    *json.Number  `json:"max,omitempty"`
	Step   *json.Number  `json:"step,omitempty"`
	Values []json.Number `json:"values,omitempty"`
}

// Spec is the authoring format, as sent when publishing and as stored in
// questions.dynamic.
type Spec struct {
	Params      map[string]Param       `json:"params,omitempty"`
	Computed    map[string]string      `json:"computed,omitempty"`
	Constraints []string               `json:"constraints,omitempty"`
	Example     map[string]json.Number `json:"example,omitempty"`
}

// IsZero reports whether the question is an ordinary, static one.
func (s Spec) IsZero() bool {
	return len(s.Params) == 0 && len(s.Computed) == 0 && len(s.Constraints) == 0 && len(s.Example) == 0
}

// Values maps every param and computed name to its decimal representation.
type Values map[string]string

type param struct {
	name   string
	min    *big.Rat
	step   *big.Rat
	values []*big.Rat
	count  int64
}

func (p param) at(i int64) *big.Rat {
	if p.values != nil {
		return p.values[i]
	}
	offset := new(big.Rat).Mul(p.step, new(big.Rat).SetInt64(i))
	return offset.Add(offset, p.min)
}

func (p param) contains(v *big.Rat) bool {
	if p.values != nil {
		for _, candidate := range p.values {
			if candidate.Cmp(v) == 0 {
				return true
			}
		}
		return false
	}
	steps := new(big.Rat).Sub(v, p.min)
	steps.Quo(steps, p.step)
	return steps.IsInt() && steps.Sign() >= 0 && steps.Cmp(new(big.Rat).SetInt64(p.count)) < 0
}

type formula struct {
	name string
	expr *expr
}

// Question is a validated Spec, ready to draw values from.
type Question struct {
	params   []param
	computed []formula // in dependency order
	// early constraints only read params. They run before any formula, so
	// they can rule out values a formula can't handle.
	early   []*expr
	late    []*expr
	example Values
}

// Compile validates a Spec, including that its example is reproduced by
// the formulas.
func Compile(s Spec) (*Question, error) {
	if len(s.Params) == 0 {
		return nil, errors.New("params is required")
	}
	q := &Question{}
	known := map[string]bool{}

	for _, name := range sortedKeys(s.Params) {
		if err := checkName(name); err != nil {
			return nil, err
		}
		p, err := compileParam(name, s.Params[name])
		if err != nil {
			return nil, fmt.Errorf("param %s: %w", name, err)
		}
		q.params = append(q.params, p)
		known[name] = true
	}

	pending := map[string]*expr{}
	for _, name := range sortedKeys(s.Computed) {
		if err := checkName(name); err != nil {
			return nil, err
		}
		if known[name] {
			return nil, fmt.Errorf("%s is both a param and a computed value", name)
		}
		e, err := parseExpr(s.Computed[name])
		if err != nil {
			return nil, err
		}
		for v := range e.vars {
			_, isParam := s.Params[v]
			_, isComputed := s.Computed[v]
			if !isParam && !isComputed {
				return nil, fmt.Errorf("formula %q: unknown name %s", e.source, v)
			}
		}
		pending[name] = e
	}

	for _, source := range s.Constraints {
		e, err := parseExpr(source)
		if err != nil {
			return nil, err
		}
		early := true
		for v := range e.vars {
			if known[v] {
				continue
			}
			if _, ok := pending[v]; !ok {
				return nil, fmt.Errorf("constraint %q: unknown name %s", source, v)
			}
			early = false
		}
		if early {
			q.early = append(q.early, e)
		} else {
			q.late = append(q.late, e)
		}
	}

	for len(pending) > 0 {
		progressed := false
		for _, name := range sortedKeys(pending) {
			if !allKnown(pending[name].vars, known) {
				continue
			}
			q.computed = append(q.computed, formula{name, pending[name]})
			known[name] = true
			delete(pending, name)
			progressed = true
		}
		if !progressed {
			return nil, fmt.Errorf("computed values depend on each other: %v", sortedKeys(pending))
		}
	}

	if err := q.compileExample(s.Example, known); err != nil {
		return nil, fmt.Errorf("example: %w", err)
	}
	return q, nil
}

func compileParam(name string, p Param) (param, error) {
	if len(p.Values) > 0 {
		if p.Min != nil || p.Max != nil || p.Step != nil {
			return param{}, errors.New("use either values, or min, max and step")
		}
		values := make([]*big.Rat, len(p.Values))
		for i, raw := range p.Values {
			v, err := parseDecimal(raw.String())
			if err != nil {
				return param{}, err
			}
			values[i] = v
		}
		return param{name: name, values: values, count: int64(len(values))}, nil
	}

	if p.Min == nil || p.Max == nil || p.Step == nil {
		return param{}, errors.New("needs either values, or min, max and step")
	}
	lo, err := parseDecimal(p.Min.String())
	if err != nil {
		return param{}, err
	}
	hi, err := parseDecimal(p.Max.String())
	if err != nil {
		return param{}, err
	}
	step, err := parseDecimal(p.Step.String())
	if err != nil {
		return param{}, err
	}
	if step.Sign() <= 0 {
		return param{}, errors.New("step must be positive")
	}
	if lo.Cmp(hi) > 0 {
		return param{}, errors.New("min is greater than max")
	}
	steps := new(big.Rat).Sub(hi, lo)
	steps.Quo(steps, step)
	if !steps.IsInt() {
		return param{}, errors.New("max can't be reached from min using this step")
	}
	if steps.Cmp(big.NewRat(maxParamCount, 1)) >= 0 {
		return param{}, errors.New("has too many possible values")
	}
	return param{name: name, min: lo, step: step, count: steps.Num().Int64() + 1}, nil
}

func (q *Question) compileExample(example map[string]json.Number, known map[string]bool) error {
	for name := range known {
		if _, ok := example[name]; !ok {
			return fmt.Errorf("%s is missing", name)
		}
	}
	for name := range example {
		if !known[name] {
			return fmt.Errorf("%s is not a param or a computed value", name)
		}
	}

	vars := env{}
	for _, p := range q.params {
		v, err := parseDecimal(example[p.name].String())
		if err != nil {
			return err
		}
		if !p.contains(v) {
			return fmt.Errorf("%s can't be %s", p.name, example[p.name])
		}
		vars[p.name] = v
	}
	values, ok, err := q.evaluate(vars)
	if err != nil {
		return err
	}
	if !ok {
		return errors.New("it doesn't satisfy the constraints")
	}
	for _, f := range q.computed {
		want, err := parseDecimal(example[f.name].String())
		if err != nil {
			return err
		}
		if vars[f.name].Cmp(want) != 0 {
			return fmt.Errorf("%s is %s, but the formula gives %s", f.name, example[f.name], values[f.name])
		}
	}
	q.example = values
	return nil
}

// evaluate fills in vars with every computed value. ok is false if a
// constraint isn't satisfied.
func (q *Question) evaluate(vars env) (values Values, ok bool, err error) {
	for _, c := range q.early {
		if ok, err := c.condition(vars); err != nil || !ok {
			return nil, false, err
		}
	}
	for _, f := range q.computed {
		v, err := f.expr.number(vars)
		if err != nil {
			return nil, false, err
		}
		vars[f.name] = v
	}
	for _, c := range q.late {
		if ok, err := c.condition(vars); err != nil || !ok {
			return nil, false, err
		}
	}

	values = make(Values, len(vars))
	for name, v := range vars {
		text, err := format(v)
		if err != nil {
			return nil, false, fmt.Errorf("%s: %w", name, err)
		}
		values[name] = text
	}
	return values, true, nil
}

// Draw picks a random combination that satisfies the constraints.
func (q *Question) Draw() (Values, error) {
	for range maxDraws {
		vars := env{}
		for _, p := range q.params {
			vars[p.name] = p.at(rand.Int64N(p.count))
		}
		values, ok, err := q.evaluate(vars)
		if err != nil {
			return nil, err
		}
		if ok {
			return values, nil
		}
	}
	return nil, ErrNoDraw
}

// Resolve returns stored if it has a value for every name in the
// question, and the example otherwise. The latter only happens when a
// question is republished with different rules during an attempt.
func (q *Question) Resolve(stored Values) Values {
	for name := range q.example {
		if _, ok := stored[name]; !ok {
			return q.example
		}
	}
	return stored
}

// Example returns the author's own set of values, which is always valid.
func (q *Question) Example() Values {
	return q.example
}

// Names returns every param and computed name.
func (q *Question) Names() []string {
	return sortedKeys(q.example)
}

// Check fuzzes the question: it runs fn over random combinations of params
// (or over all of them, if there are few), and fails if any formula or fn
// does. It also fails if the constraints rule out nearly everything. A
// problem that only rare combinations cause can still go unnoticed.
func (q *Question) Check(fn func(Values) error) error {
	total := int64(1)
	for _, p := range q.params {
		total *= p.count
		if total > checkLimit {
			total = 0
			break
		}
	}
	exhaustive := total > 0
	if !exhaustive {
		total = checkLimit
	}

	accepted := 0
	for i := range total {
		vars, rest := env{}, i
		for _, p := range q.params {
			if exhaustive {
				vars[p.name] = p.at(rest % p.count)
				rest /= p.count
			} else {
				vars[p.name] = p.at(rand.Int64N(p.count))
			}
		}
		drawn := describe(q.params, vars)
		values, ok, err := q.evaluate(vars)
		if err != nil {
			return fmt.Errorf("with %s: %w", drawn, err)
		}
		if !ok {
			continue
		}
		accepted++
		if err := fn(values); err != nil {
			return fmt.Errorf("with %s: %w", drawn, err)
		}
	}
	if float64(accepted) < minAcceptance*float64(total) {
		return fmt.Errorf("the constraints only allow %d of %d combinations, narrow the params instead", accepted, total)
	}
	return nil
}

func describe(params []param, vars env) string {
	text := ""
	for i, p := range params {
		if i > 0 {
			text += ", "
		}
		text += p.name + " = " + vars[p.name].RatString()
	}
	return text
}

// format writes a number as a plain decimal, without trailing zeros.
func format(v *big.Rat) (string, error) {
	digits, exact := v.FloatPrec()
	if !exact || digits > maxDecimals {
		return "", fmt.Errorf("%s has more than %d decimals, use round()", v.RatString(), maxDecimals)
	}
	return v.FloatString(digits), nil
}

func checkName(name string) error {
	if !namePattern.MatchString(name) {
		return fmt.Errorf("invalid name %q", name)
	}
	if _, ok := functions[name]; ok {
		return fmt.Errorf("%s is the name of a function", name)
	}
	return nil
}

func allKnown(vars, known map[string]bool) bool {
	for v := range vars {
		if !known[v] {
			return false
		}
	}
	return true
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
