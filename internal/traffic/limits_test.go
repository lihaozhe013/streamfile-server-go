package traffic

import (
	"testing"
	"time"
)

func TestLimitsConcurrentTransfersAndReleasesSlots(t *testing.T) {
	limiter := NewLimiter()
	releases := make([]func(), 0, 4)
	for index := 0; index < 4; index++ {
		release, ok := limiter.AcquireTransfer("client-a")
		if !ok {
			t.Fatalf("transfer %d should be allowed", index)
		}
		releases = append(releases, release)
	}
	if _, ok := limiter.AcquireTransfer("client-a"); ok {
		t.Fatal("fifth client transfer should be rejected")
	}
	releases[0]()
	releases[0]()
	next, ok := limiter.AcquireTransfer("client-a")
	if !ok {
		t.Fatal("released slot should be reusable")
	}
	next()
	for _, release := range releases[1:] {
		release()
	}

	globalReleases := make([]func(), 0, 16)
	for index := 0; index < 16; index++ {
		release, ok := limiter.AcquireTransfer("client-" + string(rune('a'+index)))
		if !ok {
			t.Fatalf("global transfer %d should be allowed", index)
		}
		globalReleases = append(globalReleases, release)
	}
	if _, ok := limiter.AcquireTransfer("another-client"); ok {
		t.Fatal("17th global transfer should be rejected")
	}
	globalReleases[0]()
	finalRelease, ok := limiter.AcquireTransfer("another-client")
	if !ok {
		t.Fatal("released global slot should be reusable")
	}
	finalRelease()
	for _, release := range globalReleases[1:] {
		release()
	}
}

func TestTokenBucketsMatchConfiguredRatesAndCapacities(t *testing.T) {
	now := time.Unix(0, 0)
	limiter := NewLimiterWithClock(func() time.Time { return now })

	for index := 0; index < 20; index++ {
		if !limiter.Allow("client", "GET", "/files/a.bin") {
			t.Fatalf("content request %d should be allowed", index)
		}
	}
	if limiter.Allow("client", "GET", "/files/a.bin") {
		t.Fatal("21st content request should be rate-limited")
	}
	if !limiter.Allow("client", "GET", "/api/other") {
		t.Fatal("general bucket should still have tokens")
	}
	now = now.Add(time.Minute)
	if !limiter.Allow("client", "GET", "/api/search") {
		t.Fatal("search request after refill should be allowed")
	}
	for index := 0; index < 2; index++ {
		if !limiter.Allow("client", "GET", "/api/search/file_name=x/current_dir=") {
			t.Fatalf("search request %d after refill should be allowed", index)
		}
	}
	if limiter.Allow("client", "GET", "/api/search") {
		t.Fatal("fourth search request should be rate-limited")
	}
	for index := 0; index < 10; index++ {
		if !limiter.Allow("client", "GET", "/api/list-files") {
			t.Fatalf("listing request %d should be allowed", index)
		}
	}
	if limiter.Allow("client", "GET", "/api/list-files") {
		t.Fatal("11th listing request should be rate-limited")
	}
}

func TestGlobalContentBucketAppliesAcrossClients(t *testing.T) {
	now := time.Unix(0, 0)
	limiter := NewLimiterWithClock(func() time.Time { return now })
	for index := 0; index < 20; index++ {
		if !limiter.Allow("client-"+string(rune('a'+index)), "GET", "/files/a.bin") {
			t.Fatalf("request %d should be allowed", index)
		}
	}
	if limiter.Allow("client-z", "GET", "/files/a.bin") {
		t.Fatal("21st request should hit the global content bucket")
	}
}

func TestSearchOverrideUsesSearchBucketAndHeadCountsAsRead(t *testing.T) {
	now := time.Unix(0, 0)
	limiter := NewLimiterWithClock(func() time.Time { return now })
	for index := 0; index < 3; index++ {
		if !limiter.Allow("client", "HEAD", "/api/search") {
			t.Fatalf("HEAD search %d should be allowed", index)
		}
	}
	if limiter.Allow("client", "HEAD", "/api/search") {
		t.Fatal("fourth HEAD search should be limited")
	}
}
