package verify

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

// A recording is a directory with the answers the checks got from a real lab:
// one file per command and one per HTTP request. The unit tests of this
// package replay the recording in testdata/lab instead of running a lab.

// Recorder is a Runner that also saves the output of every command that
// succeeds.
type Recorder struct {
	Runner Runner
	Dir    string
}

// Exec implements Runner.
func (r Recorder) Exec(ctx context.Context, node string, args ...string) ([]byte, error) {
	out, err := r.Runner.Exec(ctx, node, args...)
	if err != nil {
		return out, err
	}
	if err := os.WriteFile(filepath.Join(r.Dir, recordName(node, args)), out, 0o644); err != nil {
		return out, fmt.Errorf("recording the output: %w", err)
	}
	return out, nil
}

// recordName returns the file name for the output of a command in a node: the
// node and the arguments, made safe for a file name.
func recordName(node string, args []string) string {
	return fileSafe(node + "__" + strings.Join(args, "_"))
}

// RecordingTransport is an http.RoundTripper that also saves the body of
// every answer with status 200.
type RecordingTransport struct {
	Base http.RoundTripper
	Dir  string
}

// RoundTrip implements http.RoundTripper.
func (t RecordingTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	var sent []byte
	if req.Body != nil {
		var err error
		if sent, err = io.ReadAll(req.Body); err != nil {
			return nil, err
		}
		req.Body.Close()
		req.Body = io.NopCloser(bytes.NewReader(sent))
	}
	resp, err := t.Base.RoundTrip(req)
	if err != nil || resp.StatusCode != http.StatusOK {
		return resp, err
	}
	body, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil {
		return nil, err
	}
	name := httpRecordName(req.Method, req.URL.Path, req.URL.RawQuery, sent)
	if err := os.WriteFile(filepath.Join(t.Dir, name), body, 0o644); err != nil {
		return nil, fmt.Errorf("recording the answer: %w", err)
	}
	resp.Body = io.NopCloser(bytes.NewReader(body))
	return resp, nil
}

// httpRecordName returns the file name for the answer to an HTTP request. A
// request with a body gets the start of the SHA-256 of the body in its name,
// because the path alone does not tell two POST requests apart.
func httpRecordName(method, path, rawQuery string, body []byte) string {
	name := "http__" + method + "_" + path
	if query, err := url.QueryUnescape(rawQuery); err == nil && query != "" {
		name += "_" + query
	}
	if len(body) > 0 {
		sum := sha256.Sum256(body)
		name += fmt.Sprintf("__%x", sum[:4])
	}
	return fileSafe(name)
}

// fileSafe replaces every character that is not a letter, a digit, a dot, a
// hyphen or an underscore by an underscore.
func fileSafe(name string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '.', r == '-', r == '_':
			return r
		}
		return '_'
	}, name)
}
