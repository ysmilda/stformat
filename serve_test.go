package main

import (
	"bytes"
	"encoding/binary"
	"strings"
	"testing"
)

// request frames sources the way a --serve client sends them.
func request(sources ...string) string {
	var b []byte
	for _, src := range sources {
		b = binary.LittleEndian.AppendUint32(b, uint32(len(src)))
		b = append(b, src...)
	}
	return string(b)
}

type response struct {
	status  byte
	payload string
}

func parseResponses(t *testing.T, out string) []response {
	t.Helper()
	var responses []response
	b := []byte(out)
	for len(b) > 0 {
		if len(b) < 5 {
			t.Fatalf("truncated response header %q", b)
		}
		size := int(binary.LittleEndian.Uint32(b[1:5]))
		if len(b) < 5+size {
			t.Fatalf("response of %d bytes, want %d", len(b)-5, size)
		}
		responses = append(responses, response{b[0], string(b[5 : 5+size])})
		b = b[5+size:]
	}
	return responses
}

func TestServe(t *testing.T) {
	t.Parallel()
	const ignored = "// stformat:ignore\nx:=1;\n"
	out, err := runCLI(t, request("", unformattedSrc, "IF a THEN\n", "s:='é';\r\n", ignored, formattedSrc), "--serve")
	if err != nil {
		t.Fatal(err)
	}
	got := parseResponses(t, out)
	if len(got) != 6 {
		t.Fatalf("got %d responses, want 6", len(got))
	}
	want := map[int]string{0: "", 1: formattedSrc, 4: ignored, 5: formattedSrc}
	for i, payload := range want {
		if got[i].status != serveOK || got[i].payload != payload {
			t.Errorf("response %d = %+v, want %q", i, got[i], payload)
		}
	}

	// An error is reported for its own request only.
	if got[2].status != serveError || !strings.Contains(got[2].payload, "<stdin>: ") {
		t.Errorf("response to malformed source = %+v", got[2])
	}

	// The server formats exactly like --stdin.
	stdin, err := runCLI(t, "s:='é';\r\n", "--stdin")
	if err != nil {
		t.Fatal(err)
	}
	if got[3].payload != stdin {
		t.Errorf("served %q, --stdin gives %q", got[3].payload, stdin)
	}
}

func TestServeBrokenInput(t *testing.T) {
	t.Parallel()
	for name, in := range map[string]string{
		"truncated header": "\x01\x00",
		"truncated source": "\x05\x00\x00\x00ab",
		"too large":        string(bytes.Repeat([]byte{0xff}, 4)),
	} {
		if out, err := runCLI(t, in, "--serve"); err == nil || out != "" {
			t.Errorf("%s: output %q, error %v; want only an error", name, out, err)
		}
	}
}
