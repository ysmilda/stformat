package formatter

import (
	"strings"

	"github.com/ysmilda/stformat/pkg/lexer"
)

// This file decides, before any formatting, what the tokens are whose meaning
// the lexer cannot settle on its own: which identifiers open a block and which
// '+' and '-' are signs. Like clang-format's token annotator, it runs once over
// the whole stream, so every such decision is made in one place, from tokens
// alone, and can be tested without formatting anything. Looking only at tokens,
// never at line breaks, keeps the answers the same when the output is formatted
// again.

// role is what a token is, where its type leaves that open.
type role uint8

const (
	roleNone role = iota
	// roleOpener is an identifier that opens a block (NAMESPACE, STEP, GET,
	// ...); annotation.block says which.
	roleOpener
	// roleSign is a '+' or '-' in front of an operand: -1, a * -b, -(a + b).
	roleSign
	// roleBinary is a '+' or '-' between two operands.
	roleBinary
	// roleCaseLabel is the first token of what reads as a CASE label list:
	// constants, names and ranges up to a ':' (1, 2..5, E.A:). The printer
	// takes it as a label only where its block stack is directly inside a
	// CASE.
	roleCaseLabel
	// roleLabelColon is a ':' after a lone identifier at the start of a
	// statement (lbl: x := 1;). The printer takes it as the end of a jump
	// label only inside a block that is not a declaration section.
	roleLabelColon
)

// annotation holds what annotate decided about one token.
type annotation struct {
	role  role
	block blockKind // the block a roleOpener opens
}

// annotate returns an annotation for every token.
func annotate(toks []lexer.Token) []annotation {
	ann := make([]annotation, len(toks))
	for i, kind := range findOpeners(toks) {
		ann[i] = annotation{role: roleOpener, block: kind}
	}
	// A '+' or '-' behind a token that ends an operand is a binary operator;
	// behind anything else (an operator, '(', ',', ':=', a keyword) it is a
	// sign. Comments and pragmas are skipped.
	operand := false
	for i, t := range toks {
		switch t.Type {
		case lexer.TokenLineComment, lexer.TokenBlockComment, lexer.TokenPragma:
			continue
		case lexer.TokenPlus, lexer.TokenMinus:
			if operand {
				ann[i].role = roleBinary
			} else {
				ann[i].role = roleSign
			}
		}
		operand = endsValue(t.Type)
	}
	markCaseLabels(toks, ann)
	markLabelColons(toks, ann)
	return ann
}

// markCaseLabels marks each constant or name from which only label tokens
// (constants, names, ',', '..', '.', '-') lead up to a ':'. It runs right to
// left, so every token is looked at once however long a list is. A token
// that already has a role (an opener such as STEP s1 :) keeps it.
func markCaseLabels(toks []lexer.Token, ann []annotation) {
	colonAhead := false
	for i := len(toks) - 1; i >= 0; i-- {
		switch toks[i].Type {
		case lexer.TokenColon:
			colonAhead = true
		case lexer.TokenNumber, lexer.TokenBasedNumber, lexer.TokenIdent,
			lexer.TokenTrue, lexer.TokenFalse:
			if colonAhead && ann[i].role == roleNone {
				ann[i].role = roleCaseLabel
			}
		case lexer.TokenComma, lexer.TokenDotDot, lexer.TokenDot, lexer.TokenMinus:
		default:
			colonAhead = false
		}
	}
}

// markLabelColons marks each ':' that follows a lone identifier, which itself
// starts the input or follows a token after which a statement starts: ';',
// THEN, DO, ELSE, REPEAT, an END_ keyword, or a comment or pragma. Right after
// a POU header it is a declaration instead (PROGRAM P⏎x : INT;), which
// TwinCAT allows without VAR, so a POU header is deliberately not in the list.
func markLabelColons(toks []lexer.Token, ann []annotation) {
	for i := 1; i < len(toks); i++ {
		if toks[i].Type != lexer.TokenColon || toks[i-1].Type != lexer.TokenIdent {
			continue
		}
		if i == 1 {
			ann[i].role = roleLabelColon
			continue
		}
		switch before := toks[i-2].Type; before {
		case lexer.TokenSemicolon, lexer.TokenThen, lexer.TokenDo, lexer.TokenElse, lexer.TokenRepeat,
			lexer.TokenLineComment, lexer.TokenBlockComment, lexer.TokenPragma:
			ann[i].role = roleLabelColon
		default:
			if lexer.IsBlockEnd(before) {
				ann[i].role = roleLabelColon
			}
		}
	}
}

// endsValue reports whether a token of type t ends an operand, so that a '+'
// or '-' after it is binary. It differs from endsOperand, which also answers
// whether a statement can end: there a scalar type (x : INT) or EXIT counts,
// while here INT - 1 has no value before the '-', so the '-' stays a sign.
func endsValue(t lexer.TokenType) bool {
	switch t {
	case lexer.TokenIdent, lexer.TokenNumber, lexer.TokenBasedNumber, lexer.TokenString,
		lexer.TokenTimeLiteral, lexer.TokenTypedLiteral, lexer.TokenAddress,
		lexer.TokenTrue, lexer.TokenFalse,
		lexer.TokenRParen, lexer.TokenRBracket, lexer.TokenCaret:
		return true
	}
	return false
}

// contextualOpener is a block opener that the lexer leaves an identifier,
// because the word is common as a name in PLC code (a Step counter, a Set
// method). It only opens a block where findOpeners finds it closed.
type contextualOpener struct {
	word string          // uppercase spelling
	end  lexer.TokenType // the keyword that closes the block
	kind blockKind
}

var contextualOpeners = []contextualOpener{
	{"NAMESPACE", lexer.TokenEndNamespace, bNamespace},
	{"CONFIGURATION", lexer.TokenEndConfiguration, bConfig},
	{"RESOURCE", lexer.TokenEndResource, bResource},
	{"STEP", lexer.TokenEndStep, bStep},
	{"TRANSITION", lexer.TokenEndTransition, bTransition},
	{"GET", lexer.TokenEndGet, bPOU},
	{"SET", lexer.TokenEndSet, bPOU},
}

// closedBy maps a closing keyword to the block it closes, for the blocks that
// the keyword switch closes through it.
var closedBy = map[lexer.TokenType]blockKind{
	lexer.TokenEndNamespace:     bNamespace,
	lexer.TokenEndConfiguration: bConfig,
	lexer.TokenEndResource:      bResource,
	lexer.TokenEndStep:          bStep,
	lexer.TokenEndTransition:    bTransition,
}

// lookupOpener returns the contextual opener an identifier is spelled like.
func lookupOpener(lit string) (contextualOpener, bool) {
	for _, o := range contextualOpeners {
		if len(lit) == len(o.word) && strings.EqualFold(lit, o.word) {
			return o, true
		}
	}
	return contextualOpener{}, false
}

// findOpeners returns the identifiers that open a block, by token index. Such
// an identifier is spelled like a contextual opener, starts a statement, is
// not used as a value (assigned, called, indexed, dereferenced or followed
// by ';') and is closed by its keyword further on. Openers of one kind nest, so
// each closing keyword pairs with the nearest open candidate before it.
func findOpeners(toks []lexer.Token) map[int]blockKind {
	var openers map[int]blockKind
	var pending map[lexer.TokenType][]int
	for i, tok := range toks {
		if tok.Type == lexer.TokenIdent {
			o, ok := lookupOpener(tok.Literal)
			if ok && startsStatement(toks, i) && !usedAsValue(toks, i, o.kind == bTransition) {
				if pending == nil {
					pending = make(map[lexer.TokenType][]int)
				}
				pending[o.end] = append(pending[o.end], i)
			}
			continue
		}
		stack := pending[tok.Type]
		if len(stack) == 0 {
			continue
		}
		at := stack[len(stack)-1]
		pending[tok.Type] = stack[:len(stack)-1]
		if openers == nil {
			openers = make(map[int]blockKind)
		}
		o, _ := lookupOpener(toks[at].Literal)
		openers[at] = o.kind
	}
	return openers
}

// startsStatement reports whether the identifier at index i comes where a
// statement or declaration starts: at the start of the input or after a ';',
// THEN, DO, ELSE, REPEAT or END_ keyword, or right after a POU or member
// header (PROGRAM Chart, then STEP; PROPERTY P : INT, then GET). It looks only
// at tokens, never at line breaks, so formatting cannot change its answer.
func startsStatement(toks []lexer.Token, i int) bool {
	j := i - 1
	for j >= 0 && lexer.IsComment(toks[j].Type) {
		j--
	}
	if j < 0 {
		return true
	}
	switch tt := toks[j].Type; tt {
	case lexer.TokenSemicolon, lexer.TokenThen, lexer.TokenDo, lexer.TokenElse, lexer.TokenRepeat:
		return true
	default:
		if lexer.IsBlockEnd(tt) {
			return true
		}
	}
	// A header: the keyword, modifiers, a name, a return type (a dotted name,
	// POINTER TO / REFERENCE TO a type, or ARRAY[...] OF a type) and
	// EXTENDS / IMPLEMENTS lists.
	for ; j >= 0; j-- {
		switch toks[j].Type {
		case lexer.TokenProgram, lexer.TokenFunction, lexer.TokenFunctionBlock, lexer.TokenClass,
			lexer.TokenInterface, lexer.TokenMethod, lexer.TokenProperty, lexer.TokenAction:
			return true
		case lexer.TokenExtends, lexer.TokenImplements,
			lexer.TokenIdent, lexer.TokenColon, lexer.TokenDot, lexer.TokenComma,
			lexer.TokenNumber, lexer.TokenDotDot, lexer.TokenLParen, lexer.TokenRParen,
			lexer.TokenLBracket, lexer.TokenRBracket, lexer.TokenPointer, lexer.TokenReference,
			lexer.TokenRefTo, lexer.TokenTo, lexer.TokenArray, lexer.TokenOf,
			lexer.TokenPublic, lexer.TokenPrivate, lexer.TokenProtected, lexer.TokenInternal,
			lexer.TokenAbstract, lexer.TokenFinal,
			lexer.TokenLineComment, lexer.TokenBlockComment, lexer.TokenPragma:
		default:
			if !lexer.IsScalarTypeToken(toks[j].Type) {
				return false
			}
		}
	}
	return false
}

// usedAsValue reports whether the identifier at index i is used as a variable
// or called, judging by the token after it. A TRANSITION may be followed by
// its (PRIORITY := n).
func usedAsValue(toks []lexer.Token, i int, parenOK bool) bool {
	for _, t := range toks[i+1:] {
		switch t.Type {
		case lexer.TokenLineComment, lexer.TokenBlockComment, lexer.TokenPragma:
			continue
		case lexer.TokenLParen:
			return !parenOK
		case lexer.TokenAssign, lexer.TokenSAssign, lexer.TokenRAssign, lexer.TokenRefAssign,
			lexer.TokenOutputBind, lexer.TokenDot, lexer.TokenLBracket, lexer.TokenCaret,
			lexer.TokenComma, lexer.TokenSemicolon, lexer.TokenColon, lexer.TokenRParen,
			lexer.TokenEqual, lexer.TokenNotEqual, lexer.TokenLess, lexer.TokenLessEq,
			lexer.TokenGreater, lexer.TokenGreaterEq, lexer.TokenPlus, lexer.TokenMinus,
			lexer.TokenStar, lexer.TokenSlash, lexer.TokenAnd, lexer.TokenOr, lexer.TokenXor:
			return true
		}
		return false
	}
	return false
}
