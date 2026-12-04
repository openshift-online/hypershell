package backup

import (
	"net/url"
	"strings"
	"testing"
	"time"
)

var awsExampleCreds = s3Credentials{accessKeyID: "AKIAIOSFODNN7EXAMPLE", secretAccessKey: "wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY"}

func awsExampleTime(t *testing.T) time.Time {
	t.Helper()
	ts, err := time.Parse(sigV4TimeFormat, "20130524T000000Z")
	if err != nil {
		t.Fatal(err)
	}
	return ts
}

// AWS S3 documentation, "Authenticating Requests: Using Query Parameters".
func TestPresignMatchesAWSExample(t *testing.T) {
	q := presignQuery(awsExampleCreds, awsExampleTime(t), "us-east-1", "GET", "examplebucket.s3.amazonaws.com", "/test.txt", 86400)
	want := "X-Amz-Signature=aeeed9bbccd4d02ee5c0109b86d86835f995330da4c265957d157751f604d404"
	if !strings.HasSuffix(q, want) {
		t.Fatalf("presign query %q does not end with %q", q, want)
	}
}

// AWS S3 documentation, "Signature Calculations for the Authorization Header",
// example GET Object.
func TestHeaderSigningMatchesAWSExample(t *testing.T) {
	headers := map[string]string{
		"host":                 "examplebucket.s3.amazonaws.com",
		"range":                "bytes=0-9",
		"x-amz-content-sha256": emptyPayloadHash,
		"x-amz-date":           "20130524T000000Z",
	}
	auth := authorizationHeader(awsExampleCreds, awsExampleTime(t), "us-east-1", "GET", "/test.txt", url.Values{}, headers, emptyPayloadHash)
	want := "AWS4-HMAC-SHA256 Credential=AKIAIOSFODNN7EXAMPLE/20130524/us-east-1/s3/aws4_request,SignedHeaders=host;range;x-amz-content-sha256;x-amz-date,Signature=f0e8bdb87c964420e857bd35b5d6ed310bd44f0170aba48dd91039c6036bdb41"
	if auth != want {
		t.Fatalf("authorization\n got %s\nwant %s", auth, want)
	}
}

func TestAWSEscape(t *testing.T) {
	if got := awsEscape("a b/c~d+e", true); got != "a%20b/c~d%2Be" {
		t.Fatalf("got %q", got)
	}
	if got := awsEscape("a/b", false); got != "a%2Fb" {
		t.Fatalf("got %q", got)
	}
}
