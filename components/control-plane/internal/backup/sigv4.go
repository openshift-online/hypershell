package backup

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"net/url"
	"sort"
	"strings"
	"time"
)

// AWS Signature Version 4 for S3-compatible stores. Only what the backup store
// needs: header signing and query-string pre-signing with service "s3".

const (
	sigV4Algorithm   = "AWS4-HMAC-SHA256"
	sigV4Service     = "s3"
	sigV4TimeFormat  = "20060102T150405Z"
	sigV4DateFormat  = "20060102"
	unsignedPayload  = "UNSIGNED-PAYLOAD"
	emptyPayloadHash = "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"
)

type s3Credentials struct {
	accessKeyID     string
	secretAccessKey string
}

// awsEscape percent-encodes s per RFC 3986 as SigV4 requires: only unreserved
// characters stay literal. When path is true, '/' is kept.
func awsEscape(s string, path bool) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') ||
			c == '-' || c == '_' || c == '.' || c == '~' || (path && c == '/') {
			b.WriteByte(c)
			continue
		}
		b.WriteString("%")
		b.WriteString(strings.ToUpper(hex.EncodeToString([]byte{c})))
	}
	return b.String()
}

func canonicalQuery(q url.Values) string {
	keys := make([]string, 0, len(q))
	for k := range q {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var parts []string
	for _, k := range keys {
		vals := append([]string(nil), q[k]...)
		sort.Strings(vals)
		for _, v := range vals {
			parts = append(parts, awsEscape(k, false)+"="+awsEscape(v, false))
		}
	}
	return strings.Join(parts, "&")
}

// canonicalRequest builds the SigV4 canonical request. headers maps lowercase
// names to values; every header in it is signed. It returns the request and
// the signed-headers list.
func canonicalRequest(method, escapedPath string, query url.Values, headers map[string]string, payloadHash string) (string, string) {
	names := make([]string, 0, len(headers))
	for k := range headers {
		names = append(names, strings.ToLower(k))
	}
	sort.Strings(names)
	var ch strings.Builder
	lower := make(map[string]string, len(headers))
	for k, v := range headers {
		lower[strings.ToLower(k)] = v
	}
	for _, n := range names {
		ch.WriteString(n)
		ch.WriteString(":")
		ch.WriteString(strings.Join(strings.Fields(lower[n]), " "))
		ch.WriteString("\n")
	}
	signed := strings.Join(names, ";")
	if escapedPath == "" {
		escapedPath = "/"
	}
	return strings.Join([]string{method, escapedPath, canonicalQuery(query), ch.String(), signed, payloadHash}, "\n"), signed
}

func credentialScope(t time.Time, region string) string {
	return t.UTC().Format(sigV4DateFormat) + "/" + region + "/" + sigV4Service + "/aws4_request"
}

func hmacSHA256(key []byte, data string) []byte {
	m := hmac.New(sha256.New, key)
	m.Write([]byte(data))
	return m.Sum(nil)
}

// signature returns the hex SigV4 signature of a canonical request.
func signature(creds s3Credentials, t time.Time, region, canonical string) string {
	hash := sha256.Sum256([]byte(canonical))
	stringToSign := strings.Join([]string{
		sigV4Algorithm,
		t.UTC().Format(sigV4TimeFormat),
		credentialScope(t, region),
		hex.EncodeToString(hash[:]),
	}, "\n")
	k := hmacSHA256([]byte("AWS4"+creds.secretAccessKey), t.UTC().Format(sigV4DateFormat))
	k = hmacSHA256(k, region)
	k = hmacSHA256(k, sigV4Service)
	k = hmacSHA256(k, "aws4_request")
	return hex.EncodeToString(hmacSHA256(k, stringToSign))
}

// authorizationHeader signs a request whose headers (including host,
// x-amz-date, and x-amz-content-sha256) are given and returns the
// Authorization header value.
func authorizationHeader(creds s3Credentials, t time.Time, region, method, escapedPath string, query url.Values, headers map[string]string, payloadHash string) string {
	canonical, signed := canonicalRequest(method, escapedPath, query, headers, payloadHash)
	return sigV4Algorithm + " Credential=" + creds.accessKeyID + "/" + credentialScope(t, region) +
		",SignedHeaders=" + signed + ",Signature=" + signature(creds, t, region, canonical)
}

// presignQuery returns the query string of a pre-signed URL for method on
// host+escapedPath, valid for expires seconds.
func presignQuery(creds s3Credentials, t time.Time, region, method, host, escapedPath string, expires int64) string {
	q := url.Values{}
	q.Set("X-Amz-Algorithm", sigV4Algorithm)
	q.Set("X-Amz-Credential", creds.accessKeyID+"/"+credentialScope(t, region))
	q.Set("X-Amz-Date", t.UTC().Format(sigV4TimeFormat))
	q.Set("X-Amz-Expires", formatInt(expires))
	q.Set("X-Amz-SignedHeaders", "host")
	canonical, _ := canonicalRequest(method, escapedPath, q, map[string]string{"host": host}, unsignedPayload)
	sig := signature(creds, t, region, canonical)
	return canonicalQuery(q) + "&X-Amz-Signature=" + sig
}

func formatInt(n int64) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}
