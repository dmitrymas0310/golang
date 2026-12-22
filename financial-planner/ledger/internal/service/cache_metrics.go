package service

import "sync/atomic"

// CacheMetrics belongs to one application; labels never include user IDs.
type CacheMetrics struct {
	hits, misses, readErrors, writeErrors, invalidationErrors, rejectedFills atomic.Uint64
}

type CacheStats struct {
	Hits, Misses, ReadErrors, WriteErrors, InvalidationErrors, RejectedFills uint64
}

func (m *CacheMetrics) Snapshot() CacheStats {
	return CacheStats{
		Hits: m.hits.Load(), Misses: m.misses.Load(),
		ReadErrors: m.readErrors.Load(), WriteErrors: m.writeErrors.Load(),
		InvalidationErrors: m.invalidationErrors.Load(), RejectedFills: m.rejectedFills.Load(),
	}
}
