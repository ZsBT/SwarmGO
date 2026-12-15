package dockerx

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/docker/docker/api/types/registry"
	ocispec "github.com/opencontainers/image-spec/specs-go/v1"
)

type fakeDistAPI struct {
	image, auth string
	inspect     registry.DistributionInspect
	err         error
}

func (f *fakeDistAPI) DistributionInspect(ctx context.Context, image, encodedAuth string) (registry.DistributionInspect, error) {
	f.image, f.auth = image, encodedAuth
	return f.inspect, f.err
}

func TestResolveDigestPassesImage(t *testing.T) {
	fake := &fakeDistAPI{
		inspect: registry.DistributionInspect{
			Descriptor: ocispec.Descriptor{Digest: "sha256:deadbeef"},
		},
	}
	got, err := resolveDigest(context.Background(), fake, "redis:alpine", "AUTH", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if got != "sha256:deadbeef" {
		t.Fatalf("digest = %q", got)
	}
	if fake.image != "redis:alpine" || fake.auth != "AUTH" {
		t.Fatalf("lookup(%q, %q)", fake.image, fake.auth)
	}
}

func TestResolveDigestTimeoutHint(t *testing.T) {
	raw := &url.Error{
		Op:  "Get",
		URL: "http://%2Fvar%2Frun%2Fdocker.sock/v1.51/distribution/redis:alpine/json",
		Err: context.DeadlineExceeded,
	}
	fake := &fakeDistAPI{err: raw}
	_, err := resolveDigest(context.Background(), fake, "redis:alpine", "", time.Minute)
	if err == nil {
		t.Fatal("expected error")
	}
	for _, want := range []string{"redis:alpine", "timed out", "cannot reach the registry"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("message misses %q: %v", want, err)
		}
	}
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Error("original error not wrapped")
	}
}

func TestResolveDigestPassthrough(t *testing.T) {
	sentinel := errors.New("boom")
	fake := &fakeDistAPI{err: sentinel}
	_, err := resolveDigest(context.Background(), fake, "x", "", time.Minute)
	if err != sentinel {
		t.Fatalf("err = %v", err)
	}
}
