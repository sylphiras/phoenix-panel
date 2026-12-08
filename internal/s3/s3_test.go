package s3

import (
	"net/url"
	"testing"
	"time"
)

// The AWS SigV4 documentation example for a presigned GET.
func TestPresignMatchesAWSExample(t *testing.T) {
	c := &Client{
		Cfg:           Config{Region: "us-east-1", Key: "AKIAIOSFODNN7EXAMPLE", Secret: "wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY", Bucket: "examplebucket", Endpoint: "https://s3.amazonaws.com"},
		Now:           func() time.Time { return time.Date(2013, 5, 24, 0, 0, 0, 0, time.UTC) },
		noContentHash: true,
	}
	u, err := url.Parse(c.Presign("GET", "test.txt", nil, 86400*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if u.Host != "examplebucket.s3.amazonaws.com" || u.Path != "/test.txt" {
		t.Fatalf("unexpected url %s", u)
	}
	if got := u.Query().Get("X-Amz-Signature"); got != "aeeed9bbccd4d02ee5c0109b86d86835f995330da4c265957d157751f604d404" {
		t.Fatalf("signature %s", got)
	}
}

func TestCanonicalQueryEncoding(t *testing.T) {
	got := canonicalQuery(url.Values{"b": {"x y"}, "a": {"1/2"}})
	if got != "a=1%2F2&b=x%20y" {
		t.Fatalf("got %s", got)
	}
}
