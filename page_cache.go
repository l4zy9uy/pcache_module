package main

import "fmt"

type FlushFunc func(pageNo uint32, data []byte) error

type PgHdr struct {
	Dirty         bool
	refCount      int
	DirtyPagePrev *CachePage
	DirtyPageNext *CachePage
}

type MemPage struct {
	IsLeaf    bool
	CellCount int
}

type PageCache struct {
	pageSize    int
	capacity    int
	buckets     map[uint32]*CachePage
	bucketCount int
	lru         *CachePage
	freeList    *CachePage
	pageCount   int
	nRefSum     int // total number of page pins
	flushCb     FlushFunc
}

type CachePage struct {
	PgHdr
	MemPage
	// Embed b-tree page info
	PageNo uint32
	cache  *PageCache // Owning cache
	// LRU list pointers (for unpinned pages):
	lruPrev  *CachePage
	lruNext  *CachePage
	nextFree *CachePage
	// Page data buffer:
	Data     []byte
	isAnchor bool
}

// NewPageCache creates and initializes a new PageCache.
func NewPageCache(pageSize, capacity int, flushCb FlushFunc) *PageCache {
	lru := &CachePage{
		isAnchor: true,
	}
	lru.lruNext = lru
	lru.lruPrev = lru
	return &PageCache{
		pageSize:    pageSize,
		capacity:    capacity,
		buckets:     make(map[uint32]*CachePage),
		bucketCount: 0,
		lru:         lru,
		pageCount:   0,
		nRefSum:     0,
		flushCb:     flushCb,
	}
}

// Fetch retrieves and pins a page by page number.
// If createOnMiss is false, only looks up existing pages;
// if true, allocates a new page on cache miss (evicting LRU if needed).
func (pc *PageCache) Fetch(pageNo uint32, createOnMiss bool) (*CachePage, error) {
	// Lookup in cache
	if page, ok := pc.buckets[pageNo]; ok {
		// Remove from free list if unpinned
		if page.refCount == 0 {
			prev := page.lruPrev
			next := page.lruNext
			prev.lruNext = next
			next.lruPrev = prev
			page.lruPrev, page.lruNext = nil, nil
		}
		page.refCount++
		pc.nRefSum++
		return page, nil
	}
	// Not in cache
	if !createOnMiss {
		return nil, nil
	}
	// Evict if at capacity
	if pc.pageCount >= pc.capacity {
		anchor := pc.lru
		victim := anchor.lruPrev
		if victim.isAnchor || victim.refCount != 0 {
			return nil, fmt.Errorf("no unpinned pages for eviction")
		}

		// Unlink victim from free list
		victim.lruPrev.lruNext = anchor
		anchor.lruPrev = victim.lruPrev

		victim.lruPrev, victim.lruNext = nil, nil
		victim.DirtyPagePrev, victim.DirtyPageNext = nil, nil

		delete(pc.buckets, victim.PageNo)
		if victim.Dirty {
			if err := pc.flushCb(victim.PageNo, victim.Data); err != nil {
				return nil, err
			}
			victim.Dirty = false
		}

		// Recycle the same victim slot
		victim.MemPage = MemPage{} // ← clear old B-tree metadata
		victim.PageNo = pageNo
		victim.refCount = 1
		// (Reset any MemPage fields if needed, e.g. victim.IsLeaf=false, victim.CellCount=0)
		pc.buckets[pageNo] = victim
		pc.nRefSum++
		return victim, nil
	}
	if slot := pc.freeList; slot != nil {
		pc.freeList = slot.nextFree // pop it
		slot.nextFree = nil         // clear link
		slot.cache = pc             // ← set owning cache
		slot.lruPrev = nil          // ← ensure it’s not still linked
		slot.lruNext = nil
		slot.PageNo = pageNo
		slot.refCount = 1
		slot.Dirty = false
		slot.MemPage = MemPage{} // clear B-tree metadata
		pc.buckets[pageNo] = slot
		pc.nRefSum++
		return slot, nil
	}
	// Allocate new page
	page := &CachePage{
		PgHdr:   PgHdr{Dirty: false, refCount: 1},
		MemPage: MemPage{},
		PageNo:  pageNo,
		cache:   pc,
		Data:    make([]byte, pc.pageSize),
	}
	pc.buckets[pageNo] = page
	pc.pageCount++
	pc.nRefSum++
	return page, nil
}
