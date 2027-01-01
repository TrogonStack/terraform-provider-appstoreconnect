package provider

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
)

type httpHeader struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// uploadOperation is the specification's UploadOperation: one part of a file
// to send to the URL it names.
type uploadOperation struct {
	Method         string       `json:"method"`
	URL            string       `json:"url"`
	Length         int64        `json:"length"`
	Offset         int64        `json:"offset"`
	RequestHeaders []httpHeader `json:"requestHeaders,omitempty"`
}

// Apple describes the signed Blob Storage PUTs in "Uploading assets to App Store Connect".
// Check the entire reservation before sending any of the file.
func validateUploadOperations(operations []uploadOperation, size int64) error {
	parts := slices.Clone(operations)
	slices.SortFunc(parts, func(a, b uploadOperation) int { return cmp.Compare(a.Offset, b.Offset) })
	var next int64
	for _, op := range parts {
		if op.Offset != next || op.Length <= 0 || op.Length > size-next {
			return errors.New("upload operations must cover each byte of the file exactly once")
		}
		next += op.Length
		target, err := url.Parse(op.URL)
		if err != nil || target.Scheme != "https" || target.User != nil || (target.Port() != "" && target.Port() != "443") || target.Fragment != "" ||
			(!strings.HasSuffix(strings.ToLower(target.Hostname()), ".blobstore.apple.com") && !strings.HasSuffix(strings.ToLower(target.Hostname()), ".object-storage.apple.com")) {
			return errors.New("expected an HTTPS upload URL on Apple Blob Storage")
		}
		if op.Method != http.MethodPut {
			return errors.New("expected a PUT upload operation")
		}
	}
	if next != size || size == 0 {
		return errors.New("incomplete upload operations")
	}
	return nil
}

func uploadAsset(ctx context.Context, client *http.Client, operations []uploadOperation, data []byte) error {
	if err := validateUploadOperations(operations, int64(len(data))); err != nil {
		return err
	}
	for i, op := range operations {
		part := data[op.Offset : op.Offset+op.Length]
		req, err := http.NewRequestWithContext(ctx, http.MethodPut, op.URL, bytes.NewReader(part))
		if err != nil {
			return fmt.Errorf("invalid upload request for operation %d", i+1)
		}
		for _, header := range op.RequestHeaders {
			req.Header.Set(header.Name, header.Value)
		}
		resp, err := client.Do(req)
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			// Network errors and storage responses can include the signed URL.
			return fmt.Errorf("upload operation %d of %d failed during transfer", i+1, len(operations))
		}
		_ = resp.Body.Close()
		if resp.StatusCode < 200 || resp.StatusCode > 299 {
			return fmt.Errorf("upload operation %d of %d failed with HTTP %d", i+1, len(operations), resp.StatusCode)
		}
	}
	return nil
}
