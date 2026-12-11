package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"net"
	"net/http"
	"net/url"
	"time"

	"github.com/salvsens/kpo_hws/hw3/internal/api"
)

const (
	// storeService identifies Store in a dependency error.
	storeService = "store"
	// analyzeService identifies Analyze in a dependency error.
	analyzeService = "analyze"
	// storeTimeout is the maximum time for a request to Store.
	storeTimeout = 5 * time.Second
	// analyzeTimeout is the maximum time for a request to Analyze.
	analyzeTimeout = 10 * time.Second
	// maxErrorSize is the maximum size of a dependency error body to read.
	maxErrorSize = 4096
	// contentTypeHeader specifies the media type of an HTTP message.
	contentTypeHeader = "Content-Type"
	// jsonMediaType is the media type of JSON requests and responses.
	jsonMediaType = "application/json"
)

var (
	errInvalidServiceURL = errors.New("invalid service URL")
	errInvalidResponse   = errors.New("invalid response from dependency")
)

type upstream struct {
	name    string
	baseURL *url.URL
	client  *http.Client
	timeout time.Duration
}

type upstreamRequest struct {
	method       string
	path         string
	body         io.Reader
	contentType  string
	status       int
	notFoundCode string
}

type dependencyError struct {
	service string
	status  int
	code    string
	cause   error
}

// Error returns the dependency name and the cause of the failure.
func (e *dependencyError) Error() string {
	return fmt.Sprintf("%s: %v", e.service, e.cause)
}

func newUpstream(name, address string, timeout time.Duration, client *http.Client) (upstream, error) {
	base, err := url.Parse(address)
	if err != nil || base.Hostname() == "" || (base.Scheme != "http" && base.Scheme != "https") {
		return upstream{}, fmt.Errorf("configure %s: %w", name, errInvalidServiceURL)
	}
	return upstream{name: name, baseURL: base, client: client, timeout: timeout}, nil
}

func (u upstream) get(ctx context.Context, path, notFoundCode string, result any) error {
	return u.do(ctx, upstreamRequest{
		method:       http.MethodGet,
		path:         path,
		status:       http.StatusOK,
		notFoundCode: notFoundCode,
	}, result)
}

func (u upstream) do(ctx context.Context, spec upstreamRequest, result any) error {
	ctx, cancel := context.WithTimeout(ctx, u.timeout)
	defer cancel()

	address := u.baseURL.JoinPath(spec.path)
	//nolint:gosec // The service host comes from process settings. The input IDs are validated path segments.
	req, err := http.NewRequestWithContext(ctx, spec.method, address.String(), spec.body)
	if err != nil {
		return u.badResponse(err)
	}
	if spec.contentType != "" {
		req.Header.Set(contentTypeHeader, spec.contentType)
	}
	if spec.method == http.MethodPost {
		// A second upload would create a new submission.
		req.GetBody = nil
	}
	//nolint:gosec // The client uses the configured service URL and refuses redirects.
	response, err := u.client.Do(req)
	if err != nil {
		return u.requestFailure(http.StatusServiceUnavailable, err)
	}
	defer closeResponse(response.Body)
	if response.StatusCode != spec.status {
		return u.responseFailure(response, spec.notFoundCode)
	}
	if !isJSON(response) {
		return u.badResponse(errInvalidResponse)
	}
	if err := decodeJSON(response.Body, result); err != nil {
		return u.requestFailure(http.StatusBadGateway, err)
	}
	return nil
}

func (u upstream) responseFailure(response *http.Response, notFoundCode string) error {
	status := response.StatusCode
	cause := fmt.Errorf("received HTTP %d", status)
	if status != http.StatusServiceUnavailable && status != http.StatusGatewayTimeout &&
		(status != http.StatusNotFound || notFoundCode == "") && status != http.StatusBadGateway {
		return u.badResponse(cause)
	}

	var responseError api.ErrorResponse
	if isJSON(response) {
		if err := decodeJSON(io.LimitReader(response.Body, maxErrorSize), &responseError); err != nil {
			return u.requestFailure(status, err)
		}
	}
	if status == http.StatusNotFound {
		if responseError.Code != notFoundCode {
			return u.badResponse(cause)
		}
		return &dependencyError{service: u.name, status: status, code: notFoundCode, cause: cause}
	}
	failure := u.requestFailure(status, cause)
	if u.name == analyzeService && responseError.Service == storeService && responseError.Code == failure.code {
		failure.service = storeService
	}
	return failure
}

func (u upstream) badResponse(cause error) error {
	return u.requestFailure(http.StatusBadGateway, cause)
}

func (u upstream) requestFailure(status int, cause error) *dependencyError {
	netErr, ok := errors.AsType[net.Error](cause)
	if errors.Is(cause, context.DeadlineExceeded) || (ok && netErr.Timeout()) {
		status = http.StatusGatewayTimeout
	}
	switch status {
	case http.StatusGatewayTimeout:
		return &dependencyError{service: u.name, status: status, code: "service_timeout", cause: cause}
	case http.StatusServiceUnavailable:
		return &dependencyError{service: u.name, status: status, code: "service_unavailable", cause: cause}
	default:
		return &dependencyError{service: u.name, status: http.StatusBadGateway, code: "upstream_error", cause: cause}
	}
}

func isJSON(response *http.Response) bool {
	mediaType, _, err := mime.ParseMediaType(response.Header.Get(contentTypeHeader))
	return err == nil && mediaType == jsonMediaType
}

func decodeJSON(reader io.Reader, result any) error {
	decoder := json.NewDecoder(reader)
	if err := decoder.Decode(result); err != nil {
		return err
	}
	err := decoder.Decode(new(any))
	if errors.Is(err, io.EOF) {
		return nil
	}
	if err == nil {
		return errInvalidResponse
	}
	return err
}

func closeResponse(body io.Closer) {
	if err := body.Close(); err != nil {
		slog.Error("close dependency response", "error", err)
	}
}
