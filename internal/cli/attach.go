package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"regexp"
	"strings"
	"unicode"

	"github.com/spf13/cobra"

	"github.com/timestripe/timestripe-cli/internal/api"
	"github.com/timestripe/timestripe-cli/internal/output"
)

// ErrAttachmentCommitted signals that retrying the upload may duplicate a file.
var ErrAttachmentCommitted = errors.New("file attached")

func newAttachCmd(resource string) *cobra.Command {
	var filename string
	cmd := &cobra.Command{
		Use:   "attach <id> <file>",
		Short: "Upload a file and append it to the " + resource + "'s description",
		Long: "Append an inline image or file link to an existing " + resource + ". " +
			"Use - with --filename for stdin. Use --json to read the description " +
			"before and after upload and return the appended HTTPS URL. " +
			"If URL detection fails after upload, exit status 3 means the file was attached. Inspect it before retrying.",
		Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			format, err := pickFormat(cmd)
			if err != nil {
				return err
			}
			ctx := cmd.Context()
			client, err := newAPIClient(ctx)
			if err != nil {
				return err
			}
			id, path := args[0], args[1]
			name, err := attachmentName(path, filename)
			if err != nil {
				return err
			}

			// Preserve the single POST and confirmation for existing unflagged callers.
			wantURL := outputFlags.JSON || outputFlags.YAML || outputFlags.Table || outputFlags.Markdown || outputFlags.CSV
			var before string
			if wantURL {
				before, err = attachmentDescription(ctx, client, resource, id)
				if err != nil {
					return fmt.Errorf("read description before upload: %w", err)
				}
			}
			ct, body, err := encodeMultipartFile(cmd, "file", path, name)
			if err != nil {
				return err
			}
			post := client.CommentsAttachmentsCreateWithBody
			if resource == "goal" {
				post = client.GoalsAttachmentsCreateWithBody
			}
			resp, err := post(ctx, id, ct, body)
			if err != nil {
				return err
			}
			defer resp.Body.Close()
			if resp.StatusCode < 200 || resp.StatusCode >= 300 {
				data, err := io.ReadAll(resp.Body)
				if err != nil {
					return err
				}
				return apiError(resp.StatusCode, data)
			}
			_, _ = io.Copy(io.Discard, resp.Body)
			if !wantURL {
				_, err = fmt.Fprintf(cmd.OutOrStdout(), "Attached %s to %s %s\n", path, resource, id)
				return err
			}

			after, err := attachmentDescription(ctx, client, resource, id)
			var link string
			if err == nil {
				link, err = appendedURL(before, after)
			}
			if err != nil {
				return fmt.Errorf("%w to %s %s, but URL unavailable: %w. Inspect the %s before retrying to avoid duplicates", ErrAttachmentCommitted, resource, id, err, resource)
			}
			err = output.Render(cmd.OutOrStdout(), format, map[string]string{"url": link},
				&output.Tabular{Headers: []string{"URL"}, Rows: [][]string{{link}}})
			if err != nil {
				return fmt.Errorf("%w, but could not write URL: %w", ErrAttachmentCommitted, err)
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&filename, "filename", "", "filename for stdin, including extension (default stdin)")
	return cmd
}

func attachmentDescription(ctx context.Context, client *api.ClientWithResponses, resource, id string) (string, error) {
	if resource == "goal" {
		resp, err := client.GoalsRetrieveWithResponse(ctx, id)
		if err != nil {
			return "", err
		}
		if resp.StatusCode() != 200 {
			return "", apiError(resp.StatusCode(), resp.Body)
		}
		if resp.JSON200 == nil {
			return "", fmt.Errorf("missing goal data")
		}
		return ptrStr(resp.JSON200.Description), nil
	}
	resp, err := client.CommentsRetrieveWithResponse(ctx, id)
	if err != nil {
		return "", err
	}
	if resp.StatusCode() != 200 {
		return "", apiError(resp.StatusCode(), resp.Body)
	}
	if resp.JSON200 == nil {
		return "", fmt.Errorf("missing comment data")
	}
	return resp.JSON200.Description, nil
}

// Only accept one appended inline image or link. An old link, a concurrent
// edit, or unfamiliar markup must never be treated as the upload result.
var attachmentLink = regexp.MustCompile(`^!?\[(?:[^\[\]\\\r\n]|\\.|\[[^\[\]\r\n]*\])*\]\((<?https://[^\s<>\\]+>?)\)$`)

func appendedURL(before, after string) (string, error) {
	suffix, ok := strings.CutPrefix(after, strings.TrimRightFunc(before, unicode.IsSpace))
	match := attachmentLink.FindStringSubmatch(strings.TrimSpace(suffix))
	if !ok || match == nil {
		return "", fmt.Errorf("expected one appended Markdown image or link")
	}
	raw := match[1]
	if strings.HasPrefix(raw, "<") && strings.HasSuffix(raw, ">") {
		raw = raw[1 : len(raw)-1]
	} else if strings.ContainsAny(raw, "<>") {
		return "", fmt.Errorf("invalid Markdown destination")
	}
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || u.User != nil || strings.ContainsAny(raw, "\"") {
		return "", fmt.Errorf("invalid attachment URL")
	}
	depth := 0
	for _, c := range raw {
		switch c {
		case '(':
			depth++
		case ')':
			depth--
		}
		if depth < 0 {
			break
		}
	}
	if depth != 0 {
		return "", fmt.Errorf("ambiguous Markdown link")
	}
	return raw, nil
}
