package ses

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/ysmood/got"
)

// The key and time of AWS's own test suite for signatures.
const (
	testKeyID  = "AKIDEXAMPLE"
	testSecret = "wJalrXUtnFEMI/K7MDENG+bPxRfiCYEXAMPLEKEY"
)

var testTime = time.Date(2015, 8, 30, 12, 36, 0, 0, time.UTC)

// The cases get-vanilla and post-vanilla of AWS's test suite.
func TestSign(t *testing.T) {
	g := got.T(t)

	for method, signature := range map[string]string{
		http.MethodGet:  "5fa00fa31553b73ebf1942676e86291e8372ff2a2260956d9b8aae1d763fbf31",
		http.MethodPost: "5da7c1a2acd57cee7505fc6676e4e544621c30862966e37dddb68e92efbe5d6b",
	} {
		req, err := http.NewRequest(method, "https://example.amazonaws.com/", nil)
		g.E(err)

		sign(req, nil, testKeyID, testSecret, "us-east-1", "service", testTime)

		g.Eq(req.Header.Get("X-Amz-Date"), "20150830T123600Z")
		g.Desc("%s", method).Eq(req.Header.Get("Authorization"),
			"AWS4-HMAC-SHA256 Credential=AKIDEXAMPLE/20150830/us-east-1/service/aws4_request, "+
				"SignedHeaders=host;x-amz-date, Signature="+signature)
	}
}

// A request as asentry sends it. The signature is the one AWS's SDK for Go makes.
func TestSignWithBody(t *testing.T) {
	g := got.T(t)

	const body = `{"a": "ü"}`

	req, err := http.NewRequest(http.MethodPost, "https://email.eu-west-1.amazonaws.com/v2/email/outbound-emails",
		strings.NewReader(body))
	g.E(err)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "not signed")

	sign(req, []byte(body), testKeyID, testSecret, "eu-west-1", "ses", testTime)

	_, signed, _ := strings.Cut(req.Header.Get("Authorization"), "SignedHeaders=")
	g.Eq(signed, "content-type;host;x-amz-date, "+
		"Signature=7f9b6f955a478ec7d91b774332da70a1e3d26a3297aa472e6b3e903e6f17c2c7")
}
