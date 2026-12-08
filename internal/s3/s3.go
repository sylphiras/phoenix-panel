// Package s3 is a small S3 client (SigV4) for the backup driver: presigned
// URLs and the few object calls Pterodactyl's S3 backup adapter makes.
package s3

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"
)

// Config is the backups.disks.s3 configuration.
type Config struct {
	Region       string
	Key          string
	Secret       string
	Bucket       string
	Endpoint     string
	PathStyle    bool
	Accelerate   bool
	StorageClass string
}

// Client talks to one bucket.
type Client struct {
	Cfg  Config
	HTTP *http.Client
	// Now is overridable for tests.
	Now func() time.Time
	// noContentHash leaves X-Amz-Content-Sha256 out of presigned URLs
	// (tests against the AWS documentation example).
	noContentHash bool
}

func (c *Client) now() time.Time {
	if c.Now != nil {
		return c.Now().UTC()
	}
	return time.Now().UTC()
}

func (c *Client) region() string {
	if c.Cfg.Region == "" {
		return "us-east-1"
	}
	return c.Cfg.Region
}

// ObjectURL is the URL of a key in the bucket.
func (c *Client) ObjectURL(key string) *url.URL {
	path := "/" + encodePath(key)
	switch {
	case c.Cfg.Endpoint != "":
		u, err := url.Parse(strings.TrimRight(c.Cfg.Endpoint, "/"))
		if err != nil || u.Host == "" {
			u = &url.URL{Scheme: "https", Host: strings.TrimRight(c.Cfg.Endpoint, "/")}
		}
		if c.Cfg.PathStyle {
			u.Path = strings.TrimRight(u.Path, "/") + "/" + c.Cfg.Bucket + path
		} else {
			u.Host = c.Cfg.Bucket + "." + u.Host
			u.Path = strings.TrimRight(u.Path, "/") + path
		}
		u.RawPath = u.Path
		return u
	case c.Cfg.Accelerate:
		return &url.URL{Scheme: "https", Host: c.Cfg.Bucket + ".s3-accelerate.amazonaws.com", Path: path, RawPath: path}
	case c.Cfg.PathStyle:
		p := "/" + c.Cfg.Bucket + path
		return &url.URL{Scheme: "https", Host: "s3." + c.region() + ".amazonaws.com", Path: p, RawPath: p}
	}
	return &url.URL{Scheme: "https", Host: c.Cfg.Bucket + ".s3." + c.region() + ".amazonaws.com", Path: path, RawPath: path}
}

func encodePath(key string) string {
	parts := strings.Split(key, "/")
	for i, p := range parts {
		parts[i] = uriEncode(p)
	}
	return strings.Join(parts, "/")
}

func uriEncode(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		ch := s[i]
		if (ch >= 'A' && ch <= 'Z') || (ch >= 'a' && ch <= 'z') || (ch >= '0' && ch <= '9') || ch == '-' || ch == '_' || ch == '.' || ch == '~' {
			b.WriteByte(ch)
		} else {
			fmt.Fprintf(&b, "%%%02X", ch)
		}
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
			parts = append(parts, uriEncode(k)+"="+uriEncode(v))
		}
	}
	return strings.Join(parts, "&")
}

func hmacSHA256(key []byte, data string) []byte {
	m := hmac.New(sha256.New, key)
	m.Write([]byte(data))
	return m.Sum(nil)
}

func sha256Hex(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

func (c *Client) signingKey(date string) []byte {
	k := hmacSHA256([]byte("AWS4"+c.Cfg.Secret), date)
	k = hmacSHA256(k, c.region())
	k = hmacSHA256(k, "s3")
	return hmacSHA256(k, "aws4_request")
}

// Presign returns a presigned URL for method on key.
func (c *Client) Presign(method, key string, query url.Values, expires time.Duration) string {
	u := c.ObjectURL(key)
	now := c.now()
	date := now.Format("20060102")
	stamp := now.Format("20060102T150405Z")
	scope := date + "/" + c.region() + "/s3/aws4_request"
	q := url.Values{}
	for k, v := range query {
		q[k] = v
	}
	q.Set("X-Amz-Algorithm", "AWS4-HMAC-SHA256")
	q.Set("X-Amz-Credential", c.Cfg.Key+"/"+scope)
	q.Set("X-Amz-Date", stamp)
	q.Set("X-Amz-Expires", fmt.Sprint(int(expires.Seconds())))
	q.Set("X-Amz-SignedHeaders", "host")
	if !c.noContentHash {
		q.Set("X-Amz-Content-Sha256", "UNSIGNED-PAYLOAD")
	}
	cq := canonicalQuery(q)
	canonical := strings.Join([]string{method, u.EscapedPath(), cq, "host:" + u.Host + "\n", "host", "UNSIGNED-PAYLOAD"}, "\n")
	toSign := strings.Join([]string{"AWS4-HMAC-SHA256", stamp, scope, sha256Hex([]byte(canonical))}, "\n")
	sig := hex.EncodeToString(hmacSHA256(c.signingKey(date), toSign))
	u.RawQuery = cq + "&X-Amz-Signature=" + sig
	return u.String()
}

// Do sends a signed request and returns the response body. Non-2xx
// responses are errors.
func (c *Client) Do(ctx context.Context, method, key string, query url.Values, body []byte, headers map[string]string) ([]byte, error) {
	u := c.ObjectURL(key)
	u.RawQuery = canonicalQuery(query)
	now := c.now()
	date := now.Format("20060102")
	stamp := now.Format("20060102T150405Z")
	scope := date + "/" + c.region() + "/s3/aws4_request"
	payloadHash := sha256Hex(body)
	h := map[string]string{"host": u.Host, "x-amz-content-sha256": payloadHash, "x-amz-date": stamp}
	for k, v := range headers {
		h[strings.ToLower(k)] = v
	}
	names := make([]string, 0, len(h))
	for k := range h {
		names = append(names, k)
	}
	sort.Strings(names)
	var ch strings.Builder
	for _, n := range names {
		ch.WriteString(n + ":" + strings.TrimSpace(h[n]) + "\n")
	}
	signed := strings.Join(names, ";")
	canonical := strings.Join([]string{method, u.EscapedPath(), u.RawQuery, ch.String(), signed, payloadHash}, "\n")
	toSign := strings.Join([]string{"AWS4-HMAC-SHA256", stamp, scope, sha256Hex([]byte(canonical))}, "\n")
	sig := hex.EncodeToString(hmacSHA256(c.signingKey(date), toSign))
	req, err := http.NewRequestWithContext(ctx, method, u.String(), bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	for k, v := range h {
		if k != "host" {
			req.Header.Set(k, v)
		}
	}
	req.Header.Set("Authorization", fmt.Sprintf("AWS4-HMAC-SHA256 Credential=%s/%s, SignedHeaders=%s, Signature=%s", c.Cfg.Key, scope, signed, sig))
	hc := c.HTTP
	if hc == nil {
		hc = &http.Client{Timeout: 30 * time.Second}
	}
	resp, err := hc.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 300 {
		return data, fmt.Errorf("s3 %s %s: %s: %s", method, key, resp.Status, strings.TrimSpace(string(data)))
	}
	return data, nil
}

// DeleteObject deletes a key.
func (c *Client) DeleteObject(ctx context.Context, key string) error {
	_, err := c.Do(ctx, http.MethodDelete, key, nil, nil, nil)
	return err
}
