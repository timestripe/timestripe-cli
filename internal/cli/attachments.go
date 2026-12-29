package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/spf13/cobra"
)

// inlineImageExtensions are the only formats the API accepts as inline images.
var inlineImageExtensions = []string{".png", ".jpg", ".jpeg", ".gif"}

// attachmentRef matches the target of a Markdown link or image that points at an
// attachment, with or without angle brackets.
var attachmentRef = regexp.MustCompile(`\]\(\s*(?:<attachment:([^>\n]*)>|attachment:((?:[^\s()]|\([^\s()]*\))*))`)

func addAttachFlag(cmd *cobra.Command, paths *[]string) {
	cmd.Flags().StringArrayVar(paths, "attach", nil,
		"file to upload (repeatable); place it in the description with ![](attachment:name.png) or [file](attachment:name.pdf), or it goes at the end")
}

// encodeBody renders a goal or comment body, uploading any --attach files with it.
func encodeBody(body map[string]any, paths []string, resource string, updating bool) (string, io.Reader, error) {
	if len(paths) == 0 {
		return encodeJSONBody(body)
	}
	if err := checkAttachments(paths); err != nil {
		return "", nil, err
	}
	description, ok := body["description"].(string)
	if updating && !ok {
		return "", nil, fmt.Errorf("--attach on update needs --description, which replaces the current one\n"+
			"to add files to the existing description, use `timestripe %s attach <id> <file>...`", resource)
	}
	body["description"] = placeAttachments(description, paths)

	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	for key, value := range body {
		s, err := formValue(value)
		if err != nil {
			return "", nil, fmt.Errorf("encode %s: %w", key, err)
		}
		if err := w.WriteField(key, s); err != nil {
			return "", nil, err
		}
	}
	for _, path := range paths {
		if err := writeFormFile(w, "attachments", path); err != nil {
			return "", nil, err
		}
	}
	if err := w.Close(); err != nil {
		return "", nil, err
	}
	return w.FormDataContentType(), &buf, nil
}

// checkAttachments rejects missing files and repeated file names: the API tells
// files apart by name alone.
func checkAttachments(paths []string) error {
	seen := map[string]string{}
	for _, path := range paths {
		if !isFile(path) {
			return fmt.Errorf("--attach: %s is not a readable file", path)
		}
		name := filepath.Base(path)
		if prev, ok := seen[name]; ok {
			return fmt.Errorf("--attach: %s and %s have the same file name; rename one of them", prev, path)
		}
		seen[name] = path
	}
	return nil
}

func isFile(path string) bool {
	st, err := os.Stat(path)
	return err == nil && !st.IsDir()
}

// placeAttachments appends a reference for every file the description does not
// mention yet: the API rejects files that are not referenced.
func placeAttachments(description string, paths []string) string {
	mentioned := map[string]bool{}
	for _, m := range attachmentRef.FindAllStringSubmatch(description, -1) {
		name := m[1] + m[2]
		mentioned[name] = true
		if unescaped, err := url.PathUnescape(name); err == nil {
			mentioned[unescaped] = true
		}
	}
	for _, path := range paths {
		name := filepath.Base(path)
		if mentioned[name] {
			continue
		}
		link := "[file](attachment:" + strings.ReplaceAll(url.QueryEscape(name), "+", "%20") + ")"
		if slices.Contains(inlineImageExtensions, strings.ToLower(filepath.Ext(name))) {
			link = "!" + strings.Replace(link, "file", "", 1)
		}
		if description != "" {
			description = strings.TrimRight(description, "\n") + "\n\n"
		}
		description += link
	}
	return description
}

func writeFormFile(w *multipart.Writer, field, path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	fw, err := w.CreateFormFile(field, filepath.Base(path))
	if err != nil {
		return err
	}
	_, err = io.Copy(fw, f)
	return err
}

// formValue renders a JSON value as a form field. Forms have no null; the API
// reads an empty value of a nullable field as null.
func formValue(v any) (string, error) {
	switch v := v.(type) {
	case nil:
		return "", nil
	case string:
		return v, nil
	default:
		b, err := json.Marshal(v)
		return string(b), err
	}
}

// withFilename adds --filename to an attach command, which passes it on to
// attachEach.
func withFilename(cmd *cobra.Command) *cobra.Command {
	cmd.Flags().String("filename", "", "name for the file read from stdin, with its extension (default \"stdin\")")
	return cmd
}

// stdinFilename validates --filename against the files being attached.
func stdinFilename(cmd *cobra.Command, paths []string) (string, error) {
	if !cmd.Flags().Changed("filename") {
		return "stdin", nil
	}
	name, err := cmd.Flags().GetString("filename")
	if err != nil {
		return "", err
	}
	if !slices.Contains(paths, "-") {
		return "", fmt.Errorf("--filename names the file read from stdin; pass - as the file to use it")
	}
	if strings.TrimSpace(name) == "" || name == "." || name == ".." ||
		strings.ContainsAny(name, `/\`) || strings.ContainsFunc(name, unicode.IsControl) {
		return "", fmt.Errorf("--filename: %q is not a plain file name", name)
	}
	return name, nil
}

// attachEach uploads files one request at a time, in order, stopping at the
// first failure. Paths are checked up front so a typo uploads nothing.
func attachEach(cmd *cobra.Command, kind, id string, paths []string, upload func(contentType string, body io.Reader) (int, []byte, error)) error {
	stdinName, err := stdinFilename(cmd, paths)
	if err != nil {
		return err
	}
	for i, path := range paths {
		if path == "-" {
			if slices.Contains(paths[i+1:], "-") {
				return fmt.Errorf("stdin (-) can be attached only once")
			}
		} else if !isFile(path) {
			return fmt.Errorf("%s is not a readable file", path)
		}
	}
	for i, path := range paths {
		err := func() error {
			ct, r, err := encodeMultipartFile(cmd, "file", path, stdinName)
			if err != nil {
				return err
			}
			status, body, err := upload(ct, r)
			if err != nil {
				return err
			}
			if status < 200 || status >= 300 {
				return apiError(status, body)
			}
			return nil
		}()
		if err != nil {
			if len(paths) > 1 {
				return fmt.Errorf("attach %s (%d of %d files attached): %w", path, i, len(paths), err)
			}
			return err
		}
		fmt.Fprintf(cmd.OutOrStdout(), "Attached %s to %s %s\n", path, kind, id)
	}
	return nil
}
