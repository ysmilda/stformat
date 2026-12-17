package main

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"

	"github.com/ysmilda/stformat/formatter"
)

// The protocol of --serve. An editor keeps one stformat running and sends it
// any number of sources, which saves starting a process for each of them.
//
//	request:  length (uint32, little endian), ST source
//	response: status (1 byte), length (uint32, little endian), payload
//
// The payload is the formatted source for serveOK and the error message for
// serveError. Requests are answered in order; the end of the input ends the
// process. An empty request gets an empty response, so a client can use one to
// find out whether the server is up.
const (
	serveOK    = 0
	serveError = 1

	// maxRequest bounds what a client that is out of step with the protocol
	// can make the server allocate.
	maxRequest = 64 << 20
)

// runServe answers format requests from stdin on stdout until stdin ends.
func runServe(stdin io.Reader, stdout io.Writer) error {
	in := bufio.NewReader(stdin)
	for {
		var head [4]byte
		if _, err := io.ReadFull(in, head[:]); err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return fmt.Errorf("reading request: %w", err)
		}
		size := binary.LittleEndian.Uint32(head[:])
		if size > maxRequest {
			return fmt.Errorf("request of %d bytes is over the limit of %d", size, maxRequest)
		}
		src := make([]byte, size)
		if _, err := io.ReadFull(in, src); err != nil {
			return fmt.Errorf("reading request: %w", err)
		}

		status, payload := byte(serveOK), []byte(nil)
		formatted, err := formatRequest(src)
		if err != nil {
			status, payload = serveError, []byte(err.Error())
		} else {
			payload = formatted
		}

		// One write per response, so the client never waits for a second one.
		response := make([]byte, 0, 5+len(payload))
		response = append(response, status)
		response = binary.LittleEndian.AppendUint32(response, uint32(len(payload)))
		response = append(response, payload...)
		if _, err := stdout.Write(response); err != nil {
			return fmt.Errorf("writing response: %w", err)
		}
	}
}

// formatRequest formats one source like --stdin does. A panic is returned as
// an error: one source must not take the server down for the next ones.
func formatRequest(src []byte) (formatted []byte, err error) {
	defer func() {
		if r := recover(); r != nil {
			formatted, err = nil, fmt.Errorf("<stdin>: internal error: %v", r)
		}
	}()
	var buf bytes.Buffer
	if _, err := formatter.Copy(&buf, bytes.NewReader(src)); err != nil {
		return nil, fmt.Errorf("<stdin>: %w", err)
	}
	return buf.Bytes(), nil
}
