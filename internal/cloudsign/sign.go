// Package cloudsign signs translation and OCR requests with the same provider protocols.
package cloudsign

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// TC3Authorization builds the TC3-HMAC-SHA256 Authorization header for a
// POST of payload to action at host, per Tencent Cloud's signature v3.
func TC3Authorization(secretID, secretKey, service, host, action string, payload []byte, now time.Time) string {
	date := now.UTC().Format("2006-01-02")
	timestamp := strconv.FormatInt(now.Unix(), 10)
	credentialScope := date + "/" + service + "/tc3_request"
	stringToSign := tc3StringToSign(timestamp, credentialScope,
		sha256hex([]byte(tc3CanonicalRequest(host, action, payload))))
	// The key derives date → service → the request string, key first and
	// message second in every HMAC.
	kDate := hmacSHA256([]byte("TC3"+secretKey), []byte(date))
	kService := hmacSHA256(kDate, []byte(service))
	kSigning := hmacSHA256(kService, []byte("tc3_request"))
	signature := hex.EncodeToString(hmacSHA256(kSigning, []byte(stringToSign)))
	return "TC3-HMAC-SHA256 Credential=" + secretID + "/" + credentialScope +
		", SignedHeaders=content-type;host;x-tc-action" +
		", Signature=" + signature
}

// tc3CanonicalRequest is the canonical request for a POST of payload to
// action at host: the method, the path, an empty query, the three signed
// headers in ASCII order, and the payload's hash.
func tc3CanonicalRequest(host, action string, payload []byte) string {
	return strings.Join([]string{
		"POST",
		"/",
		"",
		"content-type:application/json; charset=utf-8",
		"host:" + host,
		"x-tc-action:" + strings.ToLower(action),
		"",
		"content-type;host;x-tc-action",
		sha256hex(payload),
	}, "\n")
}

// tc3StringToSign is the string the derived signing key signs.
func tc3StringToSign(timestamp, credentialScope, hashedCanonical string) string {
	return strings.Join([]string{"TC3-HMAC-SHA256", timestamp, credentialScope, hashedCanonical}, "\n")
}

func sha256hex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func hmacSHA256(key, data []byte) []byte {
	mac := hmac.New(sha256.New, key)
	mac.Write(data)
	return mac.Sum(nil)
}

func Volcengine(req *http.Request, body []byte, access, secret, service, contentType string, now time.Time) {
	const algorithm = "HMAC-SHA256"
	const signedHeaders = "content-type;host;x-content-sha256;x-date"
	const volcRegion = "cn-north-1"

	date := now.UTC().Format("20060102T150405Z")
	bodyHash := sha256hex(body)
	req.Header.Set("Content-Type", contentType)
	req.Header.Set("X-Date", date)
	req.Header.Set("X-Content-Sha256", bodyHash)

	// Canonical headers end in a newline before the signed header names.
	headers := fmt.Sprintf("content-type:%s\nhost:%s\nx-content-sha256:%s\nx-date:%s\n",
		contentType, req.Host, bodyHash, date)
	query := strings.ReplaceAll(req.URL.Query().Encode(), "+", "%20")
	canonical := strings.Join([]string{req.Method, req.URL.EscapedPath(), query, headers, signedHeaders, bodyHash}, "\n")
	scope := strings.Join([]string{date[:8], volcRegion, service, "request"}, "/")
	toSign := strings.Join([]string{algorithm, date, scope, sha256hex([]byte(canonical))}, "\n")

	key := []byte(secret)
	for _, part := range []string{date[:8], volcRegion, service, "request"} {
		key = hmacSHA256(key, []byte(part))
	}
	signature := hex.EncodeToString(hmacSHA256(key, []byte(toSign)))
	req.Header.Set("Authorization", fmt.Sprintf("%s Credential=%s/%s, SignedHeaders=%s, Signature=%s",
		algorithm, access, scope, signedHeaders, signature))
}
