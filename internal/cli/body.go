package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/textproto"
	"os"
	"path/filepath"
	"strings"
	"unicode"

	"github.com/spf13/cobra"

	"github.com/timestripe/timestripe-cli/internal/dates"
)

// loadBodyFromFile returns a JSON object read from --file (path or "-" for
// stdin). Returns an empty map when file is unset, so callers can still layer
// flag-driven fields on top.
func loadBodyFromFile(cmd *cobra.Command, file string) (map[string]any, error) {
	if file == "" {
		return map[string]any{}, nil
	}
	var r io.Reader
	if file == "-" {
		r = cmd.InOrStdin()
	} else {
		f, err := os.Open(file)
		if err != nil {
			return nil, fmt.Errorf("open %s: %w", file, err)
		}
		defer f.Close()
		r = f
	}
	var body map[string]any
	dec := json.NewDecoder(r)
	if err := dec.Decode(&body); err != nil {
		return nil, fmt.Errorf("decode JSON body from %s: %w", file, err)
	}
	if body == nil {
		body = map[string]any{}
	}
	return body, nil
}

// ifChanged assigns body[key] = value when the named flag was set on cmd.
func ifChanged(cmd *cobra.Command, flag, key string, value any, body map[string]any) {
	if cmd.Flags().Changed(flag) {
		body[key] = value
	}
}

// encodeJSONBody is a convenience that serializes body to an io.Reader and
// returns the canonical JSON content-type for the generated client's WithBody
// variants.
func encodeJSONBody(body map[string]any) (string, io.Reader, error) {
	b, err := json.Marshal(body)
	if err != nil {
		return "", nil, fmt.Errorf("encode body: %w", err)
	}
	return "application/json", bytes.NewReader(b), nil
}

func attachmentName(path, filename string) (string, error) {
	if path != "-" {
		if filename != "" {
			return "", fmt.Errorf("--filename requires stdin (-)")
		}
		filename = filepath.Base(path)
	} else if filename == "" {
		filename = "stdin"
	}
	if filename == "." || filename == ".." || strings.TrimSpace(filename) == "" || strings.ContainsAny(filename, "/\\") || strings.IndexFunc(filename, unicode.IsControl) >= 0 {
		return "", fmt.Errorf("expected a filename without directory or control characters")
	}
	return filename, nil
}

// encodeMultipartFile reads stdin for "-" after access checks have succeeded.
func encodeMultipartFile(cmd *cobra.Command, field, path, name string) (string, io.Reader, error) {
	src := cmd.InOrStdin()
	if path != "-" {
		f, err := os.Open(path)
		if err != nil {
			return "", nil, fmt.Errorf("open %s: %w", path, err)
		}
		defer f.Close()
		src = f
	}
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	contentType := mime.TypeByExtension(filepath.Ext(name))
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	header := make(textproto.MIMEHeader)
	header.Set("Content-Disposition", multipart.FileContentDisposition(field, name))
	header.Set("Content-Type", contentType)
	fw, err := w.CreatePart(header)
	if err != nil {
		return "", nil, err
	}
	if _, err := io.Copy(fw, src); err != nil {
		return "", nil, err
	}
	if err := w.Close(); err != nil {
		return "", nil, err
	}
	return w.FormDataContentType(), &buf, nil
}

// nullableString sets key from a string flag, mapping "none" to JSON null.
// Several fields are nullable in the schema but there was no way to clear one
// from a flag: passing "" sends an empty string, which the API rejects.
func nullableString(cmd *cobra.Command, flag, key, v string, body map[string]any) {
	if !cmd.Flags().Changed(flag) {
		return
	}
	if dates.IsNone(v) {
		body[key] = nil
		return
	}
	body[key] = v
}
