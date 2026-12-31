package s3store

import (
	"errors"

	"github.com/minio/minio-go/v7"
)

// safeCauses describes the store's error codes an operator can act on. Text
// here is all that SafeCause ever returns.
var safeCauses = map[string]string{
	"ExpiredToken":              "the credentials have expired",
	minio.InvalidAccessKeyID:    "the store does not know the access key",
	minio.SignatureDoesNotMatch: "the secret key does not match the access key",
	"InvalidToken":              "the session token is not valid",
	minio.AccessDenied:          "access is denied",
	minio.NoSuchBucket:          "the bucket does not exist",
}

// SafeCause describes a failed operation in fixed text that is safe for logs
// and status surfaces. The error itself is not: the store writes its message
// (and code), which can repeat a token or a signed URL, and opErr adds the
// endpoint as configured.
func SafeCause(err error) string {
	var resp minio.ErrorResponse
	if errors.As(err, &resp) {
		if cause, ok := safeCauses[resp.Code]; ok {
			return cause
		}
	}
	return "the store could not be reached or gave an unexpected answer"
}

// EndpointHost returns the host and port of a configured endpoint URL, the
// default endpoint's when raw is empty. User info and a query, which can carry
// a credential, are left out; an endpoint that does not parse yields "".
func EndpointHost(raw string) string {
	if raw == "" {
		raw = DefaultEndpoint
	}
	ep, err := parseEndpoint(raw)
	if err != nil {
		return ""
	}
	return ep.host
}
