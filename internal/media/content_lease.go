package media

import "sync"

// A content-addressed upload is shared by every request that submits the same
// bytes. Cleanup after a quota or metadata failure may only remove the file
// when no duplicate upload is still publishing or committing it. The lease
// registry counts in-flight requests per content key; the per-key lock makes
// the publish-and-retain step atomic against the final release-and-delete step
// in the same process.
type contentLease struct {
	refs int
}

var contentLeases = struct {
	sync.Mutex
	m map[string]*contentLease
}{m: make(map[string]*contentLease)}

func retainContentLease(key string) *contentLease {
	contentLeases.Lock()
	lease := contentLeases.m[key]
	if lease == nil {
		lease = &contentLease{}
		contentLeases.m[key] = lease
	}
	lease.refs++
	contentLeases.Unlock()
	return lease
}

// releaseContentLease reports whether the caller was the last holder, so only
// that caller may consider deleting the shared file.
func releaseContentLease(key string, lease *contentLease) bool {
	contentLeases.Lock()
	lease.refs--
	last := lease.refs <= 0
	if last {
		delete(contentLeases.m, key)
	}
	contentLeases.Unlock()
	return last
}

const contentLockShards = 64

var contentLocks [contentLockShards]sync.Mutex

func contentKeyLock(key string) *sync.Mutex {
	var h uint32 = 2166136261
	for i := 0; i < len(key); i++ {
		h ^= uint32(key[i])
		h *= 16777619
	}
	return &contentLocks[h%contentLockShards]
}
