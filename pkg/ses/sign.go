package ses

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"slices"
	"strings"
	"time"
)

// sign signs req as AWS wants it (Signature Version 4), with a key for a service
// in a region. Its URL must have no query, and a path without anything to escape.
func sign(req *http.Request, body []byte, keyID, secret, region, service string, now time.Time) {
	const algorithm = "AWS4-HMAC-SHA256"

	stamp := now.UTC().Format("20060102T150405Z")
	day := stamp[:8]

	req.Header.Set("X-Amz-Date", stamp)

	signed, headers := canonicalHeaders(req)
	path := req.URL.Path

	if path == "" {
		path = "/"
	}

	request := strings.Join([]string{req.Method, path, "", headers, signed, hash(body)}, "\n")
	scope := strings.Join([]string{day, region, service, "aws4_request"}, "/")
	toSign := strings.Join([]string{algorithm, stamp, scope, hash([]byte(request))}, "\n")

	key := []byte("AWS4" + secret)
	for _, part := range []string{day, region, service, "aws4_request"} {
		key = mac(key, part)
	}

	req.Header.Set("Authorization", algorithm+" Credential="+keyID+"/"+scope+
		", SignedHeaders="+signed+", Signature="+hex.EncodeToString(mac(key, toSign)))
}

// canonicalHeaders is the names of the headers to sign, and the headers as they
// are signed: the host, the type of the body, and AWS's own.
func canonicalHeaders(req *http.Request) (names, headers string) {
	values := map[string]string{"host": req.URL.Host}

	for k := range req.Header {
		if l := strings.ToLower(k); l == "content-type" || strings.HasPrefix(l, "x-amz-") {
			values[l] = strings.TrimSpace(req.Header.Get(k))
		}
	}

	keys := make([]string, 0, len(values))
	for k := range values {
		keys = append(keys, k)
	}

	slices.Sort(keys)

	var b strings.Builder
	for _, k := range keys {
		b.WriteString(k + ":" + values[k] + "\n")
	}

	return strings.Join(keys, ";"), b.String()
}

func hash(b []byte) string {
	sum := sha256.Sum256(b)

	return hex.EncodeToString(sum[:])
}

func mac(key []byte, s string) []byte {
	h := hmac.New(sha256.New, key)
	_, _ = h.Write([]byte(s))

	return h.Sum(nil)
}
