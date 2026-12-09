package media

import (
	"context"
	"os"
	"sync"
	"testing"
)

// Concurrent uploads of identical bytes must publish one content-addressed
// file and report exactly one creator. Only that creator may remove the file.
func TestConcurrentIdenticalUploadsCreateOneContentFile(t *testing.T) {
	dir := t.TempDir()
	uploader, err := NewUploader(dir, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	payload := createTestPNG(8, 8)

	const workers = 8
	results := make([]*UploadResult, workers)
	errs := make([]error, workers)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			results[i], errs[i] = uploader.SaveContext(context.Background(), bytesReader(payload), "same.png")
		}(i)
	}
	close(start)
	wg.Wait()

	created := 0
	for i := 0; i < workers; i++ {
		if errs[i] != nil {
			t.Fatalf("upload %d failed: %v", i, errs[i])
		}
		if results[i].ID != results[0].ID || results[i].StoragePath != results[0].StoragePath {
			t.Fatalf("upload %d returned a different content path", i)
		}
		if results[i].Created {
			created++
		}
	}
	if created != 1 {
		t.Fatalf("creators = %d, want exactly 1", created)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Fatalf("stored files = %v, want one content file", entries)
	}
}
