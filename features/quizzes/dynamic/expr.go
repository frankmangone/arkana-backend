package dynamic

import (
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"math/big"
	"regexp"
	"strings"
)

// maxPowBits bounds the size of a pow() result, so that a typo in a
// formula can't make the server compute an enormous number.
const maxPowBits = 4096

// maxRoundDigits is the most decimals round() accepts.
const maxRoundDigits = 6

var decimalPattern = regexp.MustCompile(`^-?(0|[1-9][0-9]*)(\.[0-9]+)?$`)

// parseDecimal reads a plain decimal number exactly, with no float
// rounding. Exponents, hex and leading zeros are rejected.
func parseDecimal(s string) (*big.Rat, error) {
	if !decimalPattern.MatchString(s) {
		return nil, fmt.Errorf("%q is not a plain decimal number", s)
	}
	r, ok := new(big.Rat).SetString(s)
	if !ok {
		return nil, fmt.Errorf("%q is not a plain decimal number", s)
	}
	return r, nil
}

type env map[string]*big.Rat

// expr is a parsed formula, along with the variables it reads.
type expr struct {
	source string
	node   ast.Expr
	vars   map[string]bool
}

// parseExpr parses a formula using Go's own expression parser. Only the
// syntax eval supports is accepted, so nothing else can ever run.
func parseExpr(source string) (*expr, error) {
	// Go's parser would treat the rest of the line as a comment, so
	// "a // n" would silently mean "a".
	if strings.Contains(source, "//") || strings.Contains(source, "/*") {
		return nil, fmt.Errorf("formula %q: // is not supported, use floor(a / b)", source)
	}
	node, err := parser.ParseExpr(source)
	if err != nil {
		return nil, fmt.Errorf("formula %q: %w", source, err)
	}
	e := &expr{source: source, node: node, vars: map[string]bool{}}
	if err := e.check(node); err != nil {
		return nil, fmt.Errorf("formula %q: %w", source, err)
	}
	return e, nil
}

func (e *expr) check(node ast.Expr) error {
	switch n := node.(type) {
	case *ast.ParenExpr:
		return e.check(n.X)
	case *ast.Ident:
		e.vars[n.Name] = true
		return nil
	case *ast.BasicLit:
		if n.Kind != token.INT && n.Kind != token.FLOAT {
			return fmt.Errorf("unsupported literal %s", n.Value)
		}
		_, err := parseDecimal(n.Value)
		return err
	case *ast.UnaryExpr:
		if n.Op != token.SUB && n.Op != token.NOT {
			return fmt.Errorf("unsupported operator %s", n.Op)
		}
		return e.check(n.X)
	case *ast.BinaryExpr:
		switch n.Op {
		case token.ADD, token.SUB, token.MUL, token.QUO, token.REM,
			token.EQL, token.NEQ, token.LSS, token.LEQ, token.GTR, token.GEQ,
			token.LAND, token.LOR:
		case token.XOR:
			return errors.New("^ is not supported, use pow(a, b)")
		default:
			return fmt.Errorf("unsupported operator %s", n.Op)
		}
		if err := e.check(n.X); err != nil {
			return err
		}
		return e.check(n.Y)
	case *ast.CallExpr:
		name, ok := n.Fun.(*ast.Ident)
		if !ok {
			return errors.New("unsupported function call")
		}
		fn, ok := functions[name.Name]
		if !ok {
			return fmt.Errorf("unknown function %s", name.Name)
		}
		if len(n.Args) != fn.args || n.Ellipsis.IsValid() {
			return fmt.Errorf("%s takes %d argument(s)", name.Name, fn.args)
		}
		for _, arg := range n.Args {
			if err := e.check(arg); err != nil {
				return err
			}
		}
		return nil
	default:
		return errors.New("unsupported syntax")
	}
}

func (e *expr) number(vars env) (*big.Rat, error) {
	v, err := eval(e.node, vars)
	if err != nil {
		return nil, fmt.Errorf("formula %q: %w", e.source, err)
	}
	r, ok := v.(*big.Rat)
	if !ok {
		return nil, fmt.Errorf("formula %q: expected a number, not a condition", e.source)
	}
	return r, nil
}

func (e *expr) condition(vars env) (bool, error) {
	v, err := eval(e.node, vars)
	if err != nil {
		return false, fmt.Errorf("constraint %q: %w", e.source, err)
	}
	b, ok := v.(bool)
	if !ok {
		return false, fmt.Errorf("constraint %q: expected a condition, not a number", e.source)
	}
	return b, nil
}

// eval returns either a *big.Rat or a bool.
func eval(node ast.Expr, vars env) (any, error) {
	switch n := node.(type) {
	case *ast.ParenExpr:
		return eval(n.X, vars)
	case *ast.Ident:
		v, ok := vars[n.Name]
		if !ok {
			return nil, fmt.Errorf("unknown name %s", n.Name)
		}
		return v, nil
	case *ast.BasicLit:
		return parseDecimal(n.Value)
	case *ast.UnaryExpr:
		v, err := eval(n.X, vars)
		if err != nil {
			return nil, err
		}
		if n.Op == token.NOT {
			b, ok := v.(bool)
			if !ok {
				return nil, errors.New("! needs a condition")
			}
			return !b, nil
		}
		r, ok := v.(*big.Rat)
		if !ok {
			return nil, errors.New("- needs a number")
		}
		return new(big.Rat).Neg(r), nil
	case *ast.BinaryExpr:
		return evalBinary(n, vars)
	case *ast.CallExpr:
		name := n.Fun.(*ast.Ident).Name
		args := make([]*big.Rat, len(n.Args))
		for i, arg := range n.Args {
			v, err := eval(arg, vars)
			if err != nil {
				return nil, err
			}
			r, ok := v.(*big.Rat)
			if !ok {
				return nil, fmt.Errorf("%s needs numbers", name)
			}
			args[i] = r
		}
		return functions[name].call(args)
	}
	return nil, errors.New("unsupported syntax")
}

func evalBinary(n *ast.BinaryExpr, vars env) (any, error) {
	left, err := eval(n.X, vars)
	if err != nil {
		return nil, err
	}

	if n.Op == token.LAND || n.Op == token.LOR {
		l, ok := left.(bool)
		if !ok {
			return nil, fmt.Errorf("%s needs conditions", n.Op)
		}
		if l == (n.Op == token.LOR) {
			return l, nil
		}
		right, err := eval(n.Y, vars)
		if err != nil {
			return nil, err
		}
		r, ok := right.(bool)
		if !ok {
			return nil, fmt.Errorf("%s needs conditions", n.Op)
		}
		return r, nil
	}

	right, err := eval(n.Y, vars)
	if err != nil {
		return nil, err
	}
	l, okL := left.(*big.Rat)
	r, okR := right.(*big.Rat)
	if !okL || !okR {
		return nil, fmt.Errorf("%s needs numbers", n.Op)
	}
	switch n.Op {
	case token.ADD:
		return new(big.Rat).Add(l, r), nil
	case token.SUB:
		return new(big.Rat).Sub(l, r), nil
	case token.MUL:
		return new(big.Rat).Mul(l, r), nil
	case token.QUO:
		if r.Sign() == 0 {
			return nil, errors.New("division by zero")
		}
		return new(big.Rat).Quo(l, r), nil
	case token.REM:
		return mod(l, r)
	case token.EQL:
		return l.Cmp(r) == 0, nil
	case token.NEQ:
		return l.Cmp(r) != 0, nil
	case token.LSS:
		return l.Cmp(r) < 0, nil
	case token.LEQ:
		return l.Cmp(r) <= 0, nil
	case token.GTR:
		return l.Cmp(r) > 0, nil
	case token.GEQ:
		return l.Cmp(r) >= 0, nil
	}
	return nil, fmt.Errorf("unsupported operator %s", n.Op)
}

// mod is the mathematical modulo: the result is always in [0, n), unlike
// Go's % operator, for which -5 % 8 is -5 instead of 3.
func mod(a, n *big.Rat) (*big.Rat, error) {
	if !a.IsInt() || !n.IsInt() {
		return nil, errors.New("% needs whole numbers")
	}
	if n.Sign() <= 0 {
		return nil, errors.New("% needs a positive modulus")
	}
	return new(big.Rat).SetInt(new(big.Int).Mod(a.Num(), n.Num())), nil
}

type function struct {
	args int
	call func(args []*big.Rat) (*big.Rat, error)
}

var functions = map[string]function{
	"floor": {1, func(a []*big.Rat) (*big.Rat, error) { return floor(a[0]), nil }},
	"round": {2, round},
	"abs":   {1, func(a []*big.Rat) (*big.Rat, error) { return new(big.Rat).Abs(a[0]), nil }},
	"min": {2, func(a []*big.Rat) (*big.Rat, error) {
		if a[0].Cmp(a[1]) <= 0 {
			return a[0], nil
		}
		return a[1], nil
	}},
	"max": {2, func(a []*big.Rat) (*big.Rat, error) {
		if a[0].Cmp(a[1]) >= 0 {
			return a[0], nil
		}
		return a[1], nil
	}},
	"pow": {2, pow},
	"gcd": {2, gcd},
	"inv": {2, inverse},
}

func floor(x *big.Rat) *big.Rat {
	// big.Int.Div rounds towards negative infinity for a positive divisor,
	// and a big.Rat's denominator is always positive.
	return new(big.Rat).SetInt(new(big.Int).Div(x.Num(), x.Denom()))
}

// round rounds half away from zero, to the given number of decimals.
func round(a []*big.Rat) (*big.Rat, error) {
	if !a[1].IsInt() || a[1].Sign() < 0 || a[1].Cmp(big.NewRat(maxRoundDigits, 1)) > 0 {
		return nil, fmt.Errorf("round needs between 0 and %d decimals", maxRoundDigits)
	}
	scale := new(big.Rat).SetInt(new(big.Int).Exp(big.NewInt(10), a[1].Num(), nil))
	shifted := new(big.Rat).Mul(new(big.Rat).Abs(a[0]), scale)
	rounded := floor(shifted.Add(shifted, big.NewRat(1, 2)))
	if a[0].Sign() < 0 {
		rounded.Neg(rounded)
	}
	return rounded.Quo(rounded, scale), nil
}

func pow(a []*big.Rat) (*big.Rat, error) {
	base, exp := a[0], a[1]
	if !exp.IsInt() || exp.Sign() < 0 || !exp.Num().IsInt64() {
		return nil, errors.New("pow needs a whole exponent of at least 0")
	}
	bits := int64(max(base.Num().BitLen(), base.Denom().BitLen()))
	e := exp.Num().Int64()
	if e > maxPowBits || bits*e > maxPowBits {
		return nil, errors.New("pow result is too large")
	}
	num := new(big.Int).Exp(base.Num(), exp.Num(), nil)
	denom := new(big.Int).Exp(base.Denom(), exp.Num(), nil)
	return new(big.Rat).SetFrac(num, denom), nil
}

func gcd(a []*big.Rat) (*big.Rat, error) {
	if !a[0].IsInt() || !a[1].IsInt() {
		return nil, errors.New("gcd needs whole numbers")
	}
	x, y := new(big.Int).Abs(a[0].Num()), new(big.Int).Abs(a[1].Num())
	return new(big.Rat).SetInt(new(big.Int).GCD(nil, nil, x, y)), nil
}

// inverse is the modular inverse of a[0] modulo a[1].
func inverse(a []*big.Rat) (*big.Rat, error) {
	reduced, err := mod(a[0], a[1])
	if err != nil {
		return nil, err
	}
	result := new(big.Int).ModInverse(reduced.Num(), a[1].Num())
	if result == nil {
		return nil, fmt.Errorf("%s has no inverse modulo %s", a[0].RatString(), a[1].RatString())
	}
	return new(big.Rat).SetInt(result), nil
}
