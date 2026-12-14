package formatter

import (
	"slices"
	"strings"
	"testing"

	"github.com/ysmilda/stformat/pkg/lexer"
)

// describe lists the tokens annotate gives one of the roles, as
// "literal:role", in order.
func describe(src string, roles ...role) string {
	toks := lexer.Lex(src)
	ann := annotate(toks)
	out := make([]string, 0, len(ann))
	for i, a := range ann {
		if !slices.Contains(roles, a.role) {
			continue
		}
		var r string
		switch a.role {
		case roleOpener:
			r = "opens " + a.block.String()
		case roleSign:
			r = "sign"
		case roleBinary:
			r = "binary"
		case roleCaseLabel:
			r = "case label"
		case roleLabelColon:
			r = "label colon"
		}
		out = append(out, toks[i].Literal+":"+r)
	}
	return strings.Join(out, " ")
}

var (
	signRoles   = []role{roleSign, roleBinary}
	openerRoles = []role{roleOpener}
	labelRoles  = []role{roleCaseLabel, roleLabelColon}
)

func TestAnnotateSigns(t *testing.T) {
	tests := []struct {
		name, src, want string
	}{
		{"after assignment", "x := -1;", "-:sign"},
		{"between operands", "x := a - 1;", "-:binary"},
		{"both", "x := -a + -b;", "-:sign +:binary -:sign"},
		{"after operator", "x := a * -b;", "-:sign"},
		{"after open paren", "x := (-a);", "-:sign"},
		{"after close paren", "x := (a) - b;", "-:binary"},
		{"after index", "x := arr[1] - b;", "-:binary"},
		{"after dereference", "x := p^ - 1;", "-:binary"},
		{"after comma", "F(a, -b);", "-:sign"},
		{"after number", "x := 1 + 2;", "+:binary"},
		{"after typed literal", "x := INT#1 - 2;", "-:binary"},
		{"after time literal", "x := T#1S - t;", "-:binary"},
		{"after TRUE", "x := TRUE - 1;", "-:binary"},
		{"after keyword", "IF -a > 0 THEN x := +1; END_IF", "-:sign +:sign"},
		{"comment skipped after operand", "x := a (* c *) - b;", "-:binary"},
		{"comment skipped after operator", "x := a * // c\n-b;", "-:sign"},
		{"pragma skipped", "x := a {attribute 'x'} - b;", "-:binary"},
		{"case label range", "CASE x OF -1..1: y := 0; END_CASE", "-:sign"},
		{"at start of input", "-1", "-:sign"},
		{"after leading comment", "(* c *) -1", "-:sign"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := describe(tt.src, signRoles...); got != tt.want {
				t.Errorf("annotate(%q) = %q, want %q", tt.src, got, tt.want)
			}
		})
	}
}

func TestAnnotateOpeners(t *testing.T) {
	tests := []struct {
		name, src, want string
	}{
		{"step", "STEP s1 : x := 1; END_STEP", "STEP:opens STEP"},
		{"step lowercase", "step s1: x := 1; end_step", "step:opens STEP"},
		{"step as variable", "Step := Step + 1;", ""},
		{"step without end", "STEP s1 : x := 1;", ""},
		{"step called", "Step(); END_STEP", ""},
		{"step indexed", "x := 1; Step[1] := 2; END_STEP", ""},
		{"steps in sequence", "STEP a: x := 1; END_STEP STEP b: y := 1; END_STEP", "STEP:opens STEP STEP:opens STEP"},
		{"transition with priority", "TRANSITION t1 (PRIORITY := 1) FROM a TO b := c; END_TRANSITION",
			"TRANSITION:opens TRANSITION"},
		{"namespace", "NAMESPACE N\nPROGRAM P END_PROGRAM\nEND_NAMESPACE", "NAMESPACE:opens NAMESPACE"},
		{"property accessors",
			"PROPERTY P : INT\nGET\nP := x;\nEND_GET\nSET\nx := P;\nEND_SET\nEND_PROPERTY",
			"GET:opens POU SET:opens POU"},
		{"set as a call", "IF b THEN Set(x); END_IF END_SET", ""},
		{"set after statement", "x := 1; SET y := 2; END_SET", "SET:opens POU"},
		{"opener mid statement", "x := Step END_STEP", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := describe(tt.src, openerRoles...); got != tt.want {
				t.Errorf("annotate(%q) = %q, want %q", tt.src, got, tt.want)
			}
		})
	}
}

func TestAnnotateLabels(t *testing.T) {
	tests := []struct {
		name, src, want string
	}{
		{"case number", "CASE x OF 1: y := 0; END_CASE", "1:case label"},
		{"case list and range", "CASE x OF 1, 2..5: y := 0; END_CASE", "1:case label 2:case label 5:case label"},
		{"case negative range", "CASE x OF -5..-1: y := 0; END_CASE", "5:case label 1:case label"},
		{"case enum value", "CASE s OF E.Idle: y := 0; END_CASE", "E:case label Idle:case label"},
		{"case based number", "CASE x OF 16#FF: y := 0; END_CASE", "16#FF:case label"},
		{"case boolean", "CASE b OF TRUE: y := 0; END_CASE", "TRUE:case label"},
		{"assignment is no label", "x := 1; y := E.A;", ""},
		{"declaration reads as label", "VAR x : INT; END_VAR", "x:case label"},
		{"declaration list", "VAR a, b : INT; END_VAR", "a:case label b:case label"},
		{"call breaks the run", "F(a) : x", ""},
		{"opener keeps its role", "STEP s1 : x := 1; END_STEP", "s1:case label"},
		{"jump label after semicolon", "x := 1; lbl: y := 2;", "lbl:case label ::label colon"},
		{"jump label after THEN", "IF a THEN lbl: x := 1; END_IF", "lbl:case label ::label colon"},
		{"jump label after END_", "END_IF lbl: x := 1;", "lbl:case label ::label colon"},
		{"jump label after comment", "(* c *) lbl: x := 1;", "lbl:case label ::label colon"},
		{"jump label at start of input", "lbl: x := 1;", "lbl:case label ::label colon"},
		{"no jump label after keyword", "PROPERTY P : INT", "P:case label"},
		{"no jump label after header", "PROGRAM P\nx : INT;", "P:case label x:case label"},
		{"no jump label after dot", "a.b : c", "a:case label b:case label"},
		// STEP is not a statement start after a case label, so it stays an
		// identifier, as before annotate; SFC steps never sit in a CASE.
		{"step in a case", "CASE x OF 1: STEP s1 : y := 1; END_STEP END_CASE",
			"1:case label STEP:case label s1:case label"},
		{"jump label after pragma", "{attribute 'a'} lbl: x := 1;", "lbl:case label ::label colon"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := describe(tt.src, labelRoles...); got != tt.want {
				t.Errorf("annotate(%q) = %q, want %q", tt.src, got, tt.want)
			}
		})
	}
}
