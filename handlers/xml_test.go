package handlers

import (
	"bytes"
	"encoding/xml"
	"errors"
	"io"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ysmilda/stformat/formatter"
)

// TestXMLFiles formats every testdata/*.in.{tcpou,tcgvl,tcdut,tcio} file and
// compares the result against its .golden. counterpart.
//
// runGolden also checks idempotency, and that the ST inside the CDATA sections
// kept every token, so this is the whole check for a TwinCAT fixture. The plain
// ST half is TestSTFiles.
func TestXMLFiles(t *testing.T) {
	t.Parallel()
	h := &XMLHandler{}
	for _, f := range globInputs(t, "tcpou", "tcgvl", "tcdut", "tcio") {
		t.Run(filepath.Base(f), func(t *testing.T) {
			t.Parallel()
			runGolden(t, h, f)
		})
	}
}

// extractSTBlocks returns the trimmed ST source inside every <Declaration>
// and <ST> CDATA block, mirroring the XMLHandler's selection logic. Each entry
// carries the byte range of the CDATA section it came from, so that a caller can
// put a modified block back where it found it.
func extractSTBlocks(src []byte) []string {
	out := make([]string, 0, 8)
	for _, b := range stBlockRanges(src) {
		out = append(out, strings.TrimSpace(string(src[b.from:b.to])))
	}
	return out
}

// stBlock is one ST-carrying CDATA section and where it sits in the file.
type stBlock struct {
	from, to int // the body of the CDATA section, without the delimiters
}

// stBlockRanges returns the CDATA sections of a TwinCAT XML file that hold ST,
// in the order they appear.
func stBlockRanges(src []byte) []stBlock {
	out := make([]stBlock, 0, 8)
	dec := xml.NewDecoder(bytes.NewReader(src))
	var stack []string
	tokStart := int64(0)
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil
		}
		tokEnd := dec.InputOffset()
		switch t := tok.(type) {
		case xml.StartElement:
			stack = append(stack, t.Name.Local)
		case xml.EndElement:
			if len(stack) > 0 {
				stack = stack[:len(stack)-1]
			}
		case xml.CharData:
			if isSTBlock(stack) && isCDATA(src, tokStart, tokEnd) {
				if inner := strings.TrimSpace(string(t)); inner != "" {
					out = append(out, stBlock{from: int(tokStart) + len("<![CDATA["), to: int(tokEnd) - len("]]>")})
				}
			}
		}
		tokStart = tokEnd
	}
	return out
}

// TestXMLMalformed checks that malformed XML is reported as an error rather
// than being silently rewritten.
func TestXMLMalformed(t *testing.T) {
	t.Parallel()
	in := []byte("<Declaration></Declaration></unbalanced>")
	if _, err := (&XMLHandler{}).Format(in); err == nil {
		t.Error("expected error for malformed XML, got nil")
	}
}

// TestXMLLineEnding checks that formatting an XML file keeps the line ending
// it uses, including the line breaks inserted around a CDATA section. The XML
// outside the sections is never touched. The second section has line breaks of
// its own: the XML decoder turns CRLF into LF in CDATA, so reading the section
// from the decoder used to write LF lines into a CRLF file.
func TestXMLLineEnding(t *testing.T) {
	t.Parallel()
	lf := "<?xml version=\"1.0\"?>\n<TcPlcObject>\n  <POU Name=\"P\" Id=\"{1}\">\n" +
		"    <Declaration><![CDATA[TYPE t : STRUCT a : INT; END_STRUCT END_TYPE]]></Declaration>\n" +
		"    <Implementation>\n      <ST><![CDATA[// step\nx := 1;\nIF x > 0 THEN\ny := 2;\nEND_IF\n]]></ST>\n    </Implementation>\n" +
		"  </POU>\n</TcPlcObject>\n"
	crlf := strings.ReplaceAll(lf, "\n", "\r\n")

	for _, in := range []string{lf, crlf} {
		out, err := (&XMLHandler{}).Format([]byte(in))
		if err != nil {
			t.Fatalf("Format: %v", err)
		}
		got := string(out)
		crlfIn := strings.Contains(in, "\r\n")
		if crlfIn != strings.Contains(got, "\r\n") {
			t.Errorf("line ending changed for CRLF=%v input: %q", crlfIn, got)
		}
		// No mixing: an LF file must gain no carriage return at all.
		if !crlfIn && strings.Contains(got, "\r") {
			t.Errorf("unexpected carriage returns: %q", got)
		}
		// And a CRLF file must not keep a bare LF.
		if crlfIn && strings.Count(got, "\n") != strings.Count(got, "\r\n") {
			t.Errorf("mixed line endings: %q", got)
		}
		if again, err := (&XMLHandler{}).Format(out); err != nil || string(again) != got {
			t.Errorf("not idempotent: %q", string(again))
		}
	}
}

// TestXMLBodyLabels checks that `name :` at a statement start is a jump label
// in an <ST> section, which holds a body without its POU header, and a
// declaration in a <Declaration> section, even one without a VAR block.
func TestXMLBodyLabels(t *testing.T) {
	t.Parallel()
	in := "<?xml version=\"1.0\"?>\n<TcPlcObject>\n  <POU Name=\"P\" Id=\"{1}\">\n" +
		"    <Declaration><![CDATA[PROGRAM P\nx :INT;\n]]></Declaration>\n" +
		"    <Implementation>\n      <ST><![CDATA[lbl :x:=1;\nJMP lbl;\n]]></ST>\n    </Implementation>\n" +
		"  </POU>\n</TcPlcObject>\n"
	out, err := (&XMLHandler{}).Format([]byte(in))
	if err != nil {
		t.Fatalf("Format: %v", err)
	}
	got := string(out)
	for _, want := range []string{"[CDATA[\nPROGRAM P\nx : INT;\n]]", "[CDATA[\nlbl: x := 1;\nJMP lbl;\n]]"} {
		if !strings.Contains(got, want) {
			t.Errorf("output lacks %q:\n%s", want, got)
		}
	}
}

// TestLooksLikeST checks that prose in a CDATA section is not mistaken for ST.
// It used to be, because the guard accepted any text with two or more words,
// and keywords in the prose were then uppercased.
func TestLooksLikeST(t *testing.T) {
	t.Parallel()
	cases := map[string]bool{
		"not-CDATA":                             false,
		"some prose, not code":                  false,
		"Returns: the number of items written.": false,
		"":                                      false,
		"x := 1;":                               true,
		"FUNCTION f : BOOL":                     true,
		"TYPE S : STRUCT a : INT; END_STRUCT":   true,
		"(key := 'aaa', description := 'slot')": true,
		"arr : ARRAY[0..3] OF INT;":             true,
		"s : STRING(80) := 'hi';":               true,
		"//note\nMETHOD m : UDINT\nVAR_INPUT\nEND_VAR": true,
		"{attribute 'x'}\n(* a *)\nPROPERTY p : BOOL":  true,
		"VAR\nEND_VAR":              true,
		"PUBLIC\nVAR\nEND_VAR":      true,
		"Public API for the module": false,
		"// only a comment":         false,
	}
	for in, want := range cases {
		if got := looksLikeST(in); got != want {
			t.Errorf("looksLikeST(%q) = %v, want %v", in, got, want)
		}
	}
}

// TestRegistryExtensionMapping verifies that each supported extension is
// routed to the correct handler.
func TestRegistryExtensionMapping(t *testing.T) {
	t.Parallel()
	r := NewRegistry()
	for _, ext := range []string{".tcpou", ".tcgvl", ".tcdut", ".tcio"} {
		h, err := r.ForExtension(ext)
		if err != nil {
			t.Errorf("ForExtension(%q): %v", ext, err)
			continue
		}
		if _, ok := h.(*XMLHandler); !ok {
			t.Errorf("ForExtension(%q): expected xml handler, got %T", ext, h)
		}
	}
	for _, ext := range []string{".st", ".iecst", ".tcst"} {
		h, err := r.ForExtension(ext)
		if err != nil {
			t.Errorf("ForExtension(%q): %v", ext, err)
			continue
		}
		if _, ok := h.(*STHandler); !ok {
			t.Errorf("ForExtension(%q): expected st handler, got %T", ext, h)
		}
	}
}

// TestRegistryIgnoresOtherXML guards against formatting arbitrary XML: a
// directory walk must not pick up .xml or .tcproj files, whose <ST> or
// <Declaration> elements need not hold Structured Text.
func TestRegistryIgnoresOtherXML(t *testing.T) {
	t.Parallel()
	r := NewRegistry()
	for _, ext := range []string{".xml", ".tcproj", ".plcproj"} {
		if _, err := r.ForExtension(ext); err == nil {
			t.Errorf("ForExtension(%q) found a handler, want ErrUnsupportedFileType", ext)
		}
	}
}

// TestXMLSyntaxErrorLine checks that a syntax error in an ST section names the
// line of the TwinCAT file, not of the section.
func TestXMLSyntaxErrorLine(t *testing.T) {
	t.Parallel()
	src := "<?xml version=\"1.0\" encoding=\"utf-8\"?>\n" +
		"<TcPlcObject>\n" +
		"  <POU Name=\"P\">\n" +
		"    <Declaration><![CDATA[PROGRAM P\nVAR\nEND_VAR]]></Declaration>\n" +
		"    <Implementation>\n" +
		"      <ST><![CDATA[\nx := 1;\nIF a THEN\ny := 2;\n]]></ST>\n" +
		"    </Implementation>\n" +
		"  </POU>\n" +
		"</TcPlcObject>\n"
	_, err := (&XMLHandler{}).Format([]byte(src))
	var se *formatter.SyntaxError
	if !errors.As(err, &se) {
		t.Fatalf("Format: %v, want a *formatter.SyntaxError", err)
	}
	// IF a THEN is on line 10 of the file.
	if se.Line != 10 || se.Msg != "IF is never closed" {
		t.Errorf("error = %v, want line 10: IF is never closed", se)
	}
}
