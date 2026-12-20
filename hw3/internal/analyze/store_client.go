package analyze

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"net"
	"net/http"
	"time"

	"github.com/salvsens/kpo_hws/hw3/internal/api"
)

const (
	// storeTimeout is the maximum time to get an artifact from Store.
	storeTimeout = 5 * time.Second
	// artifactMediaType is the media type of an artifact from Store.
	artifactMediaType = "application/octet-stream"
)

var (
	errStoreUnavailable = errors.New("store unavailable")
	errStoreTimeout     = errors.New("store timeout")
	errStoreResponse    = errors.New("unexpected store response")
)

func (s *Service) readArtifact(ctx context.Context, submissionID, artifactID string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, storeTimeout)
	defer cancel()

	address := s.storeURL.JoinPath("internal", "submissions", submissionID, "artifacts", artifactID)
	//nolint:gosec // The Store host comes from process settings. The input IDs are hexadecimal.
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, address.String(), nil)
	if err != nil {
		return nil, fmt.Errorf("create artifact request: %w", err)
	}
	//nolint:gosec // The client uses the configured Store URL and refuses redirects.
	response, err := s.client.Do(request)
	if err != nil {
		return nil, storeRequestError(err, errStoreUnavailable)
	}
	defer closeInput(response.Body)

	if response.StatusCode != http.StatusOK {
		kind := errStoreResponse
		switch response.StatusCode {
		case http.StatusServiceUnavailable:
			kind = errStoreUnavailable
		case http.StatusGatewayTimeout:
			kind = errStoreTimeout
		}
		return nil, fmt.Errorf("%w: HTTP status %d", kind, response.StatusCode)
	}
	return readArtifactBody(response)
}

func readArtifactBody(response *http.Response) ([]byte, error) {
	mediaType, _, err := mime.ParseMediaType(response.Header.Get(contentTypeHeader))
	if err != nil || mediaType != artifactMediaType {
		return nil, fmt.Errorf("%w: invalid artifact media type", errStoreResponse)
	}
	if response.ContentLength > api.MaxArtifactSize {
		return nil, fmt.Errorf("%w: artifact exceeds the size limit", errStoreResponse)
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, api.MaxArtifactSize+1))
	if err != nil {
		return nil, storeRequestError(err, errStoreResponse)
	}
	if len(data) > api.MaxArtifactSize {
		return nil, fmt.Errorf("%w: artifact exceeds the size limit", errStoreResponse)
	}
	return data, nil
}

func storeRequestError(err, kind error) error {
	timeout, ok := errors.AsType[net.Error](err)
	if errors.Is(err, context.DeadlineExceeded) || (ok && timeout.Timeout()) {
		kind = errStoreTimeout
	}
	return fmt.Errorf("%w: %w", kind, err)
}

func closeInput(input io.Closer) {
	if err := input.Close(); err != nil {
		slog.Error("close input", "error", err)
	}
}
