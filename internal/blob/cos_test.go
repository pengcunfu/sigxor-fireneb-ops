package blob

import (
	"context"
	"strings"
	"testing"
	"time"
)

func testCOS(t *testing.T) *COS {
	t.Helper()
	c, err := NewCOS(COSConfig{
		SecretID:   "AKIDtest",
		SecretKey:  "secret-test",
		Bucket:     "databak-1250000000",
		Region:     "ap-guangzhou",
		Prefix:     "databak/",
		PresignTTL: 5 * time.Minute,
	}, t.TempDir())
	if err != nil {
		t.Fatalf("NewCOS: %v", err)
	}
	return c
}

func TestCOSInfo(t *testing.T) {
	c := testCOS(t)
	info := c.Info()
	if info.Kind != "cos" || !info.Presigned {
		t.Fatalf("info = %+v", info)
	}
	if !strings.Contains(info.Location, "databak-1250000000.cos.ap-guangzhou.myqcloud.com") {
		t.Fatalf("location = %q", info.Location)
	}
	if info.Prefix != "databak/" || info.PresignTTLSeconds != 300 {
		t.Fatalf("info = %+v", info)
	}
}

func TestCOSPresignDownloadURL(t *testing.T) {
	c := testCOS(t)
	u, err := c.PresignGet(context.Background(), "databak/1/2026/10/abc.bin", "演示备份.sql", 5*time.Minute)
	if err != nil {
		t.Fatalf("PresignGet: %v", err)
	}
	for _, want := range []string{
		"databak-1250000000.cos.ap-guangzhou.myqcloud.com",
		"databak/1/2026/10/abc.bin",
		"q-sign-algorithm=sha1",
		"response-content-disposition=",
		"response-content-type=application%2Foctet-stream",
	} {
		if !strings.Contains(u, want) {
			t.Fatalf("presigned URL missing %q:\n%s", want, u)
		}
	}
}

func TestCOSValidation(t *testing.T) {
	_, err := NewCOS(COSConfig{Region: "ap-guangzhou"}, t.TempDir())
	if err == nil || !strings.Contains(err.Error(), "bucket") {
		t.Fatalf("err = %v", err)
	}
	_, err = NewCOS(COSConfig{Bucket: "b", Region: "ap-guangzhou"}, t.TempDir())
	if err == nil || !strings.Contains(err.Error(), "secret_id") {
		t.Fatalf("err = %v", err)
	}
}

func TestCOSCustomEndpoint(t *testing.T) {
	c, err := NewCOS(COSConfig{
		SecretID: "ak", SecretKey: "sk", Bucket: "b-125", Region: "ap-guangzhou",
		Endpoint: "cos.accelerate.myqcloud.com", Prefix: "/backup/",
	}, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(c.Info().Location, "b-125.cos.accelerate.myqcloud.com") {
		t.Fatalf("location = %q", c.Info().Location)
	}
	if c.Info().Prefix != "backup/" {
		t.Fatalf("prefix = %q", c.Info().Prefix)
	}
}
