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
		Bucket:     "sigxoroperations-1250000000",
		Region:     "ap-guangzhou",
		Prefix:     "SigxorOperations/",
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
	if !strings.Contains(info.Location, "sigxoroperations-1250000000.cos.ap-guangzhou.myqcloud.com") {
		t.Fatalf("location = %q", info.Location)
	}
	if info.Prefix != "SigxorOperations/" || info.PresignTTLSeconds != 300 {
		t.Fatalf("info = %+v", info)
	}
}

func TestCOSPresignDownloadURL(t *testing.T) {
	c := testCOS(t)
	u, err := c.PresignGet(context.Background(), "SigxorOperations/1/2026/10/abc.bin", "演示备份.sql", 5*time.Minute)
	if err != nil {
		t.Fatalf("PresignGet: %v", err)
	}
	for _, want := range []string{
		"sigxoroperations-1250000000.cos.ap-guangzhou.myqcloud.com",
		"SigxorOperations/1/2026/10/abc.bin",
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

func TestCOSNewKey(t *testing.T) {
	c := testCOS(t)
	key, err := c.NewKey(7)
	if err != nil {
		t.Fatalf("NewKey: %v", err)
	}
	if !strings.HasPrefix(key, "SigxorOperations/7/") || !strings.HasSuffix(key, ".bin") {
		t.Fatalf("key = %q", key)
	}
	other, _ := c.NewKey(7)
	if key == other {
		t.Fatal("NewKey returned a duplicate key")
	}
}

func TestCOSPresignPut(t *testing.T) {
	c := testCOS(t)
	key := "SigxorOperations/1/2026/10/abc.bin"
	up, err := c.PresignPut(context.Background(), key, time.Hour)
	if err != nil {
		t.Fatalf("PresignPut: %v", err)
	}
	if up.Method != "PUT" {
		t.Fatalf("method = %q", up.Method)
	}
	for _, want := range []string{
		"sigxoroperations-1250000000.cos.ap-guangzhou.myqcloud.com",
		"q-sign-algorithm=sha1",
		"q-header-list=",
		"content-type",
	} {
		if !strings.Contains(up.URL, want) {
			t.Fatalf("presigned URL missing %q:\n%s", want, up.URL)
		}
	}
	if up.Headers["content-type"] != "application/octet-stream" {
		t.Fatalf("headers = %+v", up.Headers)
	}
	if up.ExpiresAt.Before(time.Now()) {
		t.Fatalf("expiresAt = %v", up.ExpiresAt)
	}
	if !c.Info().DirectUpload {
		t.Fatal("Info().DirectUpload = false")
	}
}

func TestCOSPresignPutSignsSSEAndStorageClass(t *testing.T) {
	c, err := NewCOS(COSConfig{
		SecretID: "ak", SecretKey: "sk", Bucket: "b-125", Region: "ap-guangzhou",
		SSE: "AES256", StorageClass: "STANDARD_IA",
	}, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	up, err := c.PresignPut(context.Background(), "b/1/2026/10/x.bin", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if up.Headers["x-cos-server-side-encryption"] != "AES256" {
		t.Fatalf("headers = %+v", up.Headers)
	}
	if up.Headers["x-cos-storage-class"] != "STANDARD_IA" {
		t.Fatalf("headers = %+v", up.Headers)
	}
	for _, want := range []string{"x-cos-server-side-encryption", "x-cos-storage-class"} {
		if !strings.Contains(up.URL, want) {
			t.Fatalf("presigned URL does not sign %q:\n%s", want, up.URL)
		}
	}
}
