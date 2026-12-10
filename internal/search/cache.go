package search

import (
	"bufio"
	"encoding/binary"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/OUBIGFA/FreeFolio/internal/vault"
)

const (
	cacheMagic                 = "ARCMSCH\x01"
	cacheVersion        uint32 = 6                           // contiguous bodies, then compact list metadata
	compactCacheVersion        = 5                           // first version with separate metadata
	legacyCacheVersion         = 4                           // metadata interleaved with bodies
	cacheHeadLen               = len(cacheMagic) + 4 + 8 + 4 // magic(8) + ver(4) + gen(8) + count(4)
	cacheMinRec                = 4*4 + 4 + 4 + 4 + 20 + 4    // 4 strs + linksCount + tagsCount + size/mod + textLen
)

// inlineTextBudget caps how many bytes of extracted document text an Index
// keeps directly in RAM when backed by a disk cache file. Workspaces above this
// budget keep metadata, icons, links, and tags in RAM and stream document text
// on demand from search-cache.bin.
var inlineTextBudget int64 = 4 << 20

var (
	errInvalidCache = errors.New("search: invalid or incompatible disk cache")
	cacheGenSeq     atomic.Uint64
	cacheLocks      sync.Map // clean path -> *sync.RWMutex
)

func nextCacheGen() uint64 {
	n := cacheGenSeq.Add(1)
	now := uint64(time.Now().UnixNano())
	gen := (now << 16) ^ n
	if gen == 0 {
		gen = 1
	}
	return gen
}

func cacheLockFor(path string) *sync.RWMutex {
	clean := filepath.Clean(path)
	if v, ok := cacheLocks.Load(clean); ok {
		return v.(*sync.RWMutex)
	}
	mu := &sync.RWMutex{}
	actual, _ := cacheLocks.LoadOrStore(clean, mu)
	return actual.(*sync.RWMutex)
}

type cacheReader struct {
	mu      *sync.RWMutex
	f       *os.File
	size    int64
	gen     uint64
	version uint32
	buf     []byte
}

// openCacheReader opens path under its read lock and verifies that its header
// matches wantGen (when wantGen != 0). Callers must invoke close() before
// returning or taking a write lock on the same path.
func openCacheReader(path string, wantGen uint64) *cacheReader {
	if path == "" {
		return nil
	}
	mu := cacheLockFor(path)
	mu.RLock()
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() < int64(cacheHeadLen) {
		mu.RUnlock()
		return nil
	}
	f, err := os.Open(path)
	if err != nil {
		mu.RUnlock()
		return nil
	}
	var head [cacheHeadLen]byte
	if _, err := io.ReadFull(f, head[:]); err != nil {
		_ = f.Close()
		mu.RUnlock()
		return nil
	}
	version := binary.LittleEndian.Uint32(head[len(cacheMagic):])
	if string(head[:len(cacheMagic)]) != cacheMagic || (version < legacyCacheVersion || version > cacheVersion) {
		_ = f.Close()
		mu.RUnlock()
		return nil
	}
	gen := binary.LittleEndian.Uint64(head[len(cacheMagic)+4:])
	if wantGen != 0 && gen != wantGen {
		_ = f.Close()
		mu.RUnlock()
		return nil
	}
	size := info.Size()
	if version >= compactCacheVersion {
		var err error
		size, err = cacheMetadataOffset(f, size)
		if err != nil {
			_ = f.Close()
			mu.RUnlock()
			return nil
		}
	}
	return &cacheReader{mu: mu, f: f, size: size, gen: gen, version: version}
}

// The final offset locates metadata without reading bodies. Keeping both in
// one atomically replaced file preserves the generation check for lazy reads.
func cacheMetadataOffset(f io.ReaderAt, size int64) (int64, error) {
	if size < int64(cacheHeadLen+8) {
		return 0, errInvalidCache
	}
	var tail [8]byte
	if _, err := f.ReadAt(tail[:], size-8); err != nil {
		return 0, err
	}
	offset := binary.LittleEndian.Uint64(tail[:])
	if offset < uint64(cacheHeadLen) || offset > uint64(size-8) {
		return 0, errInvalidCache
	}
	return int64(offset), nil
}

func (cr *cacheReader) close() {
	if cr == nil {
		return
	}
	if cr.f != nil {
		_ = cr.f.Close()
		cr.f = nil
	}
	if cr.mu != nil {
		cr.mu.RUnlock()
		cr.mu = nil
	}
	cr.buf = nil
}

const maxReaderReuseBuf = 256 << 10

// readBytes reads n bytes at off into a reusable buffer (valid until the next
// readBytes call on cr). Returns ok=false on EOF/corruption/bounds errors.
func (cr *cacheReader) readBytes(off int64, n uint32) ([]byte, bool) {
	if n == 0 {
		return nil, true
	}
	if cr == nil || cr.f == nil || off < int64(cacheHeadLen) || off+int64(n) > cr.size {
		return nil, false
	}
	length := int(n)
	var dst []byte
	if length <= maxReaderReuseBuf {
		if cap(cr.buf) < length {
			cr.buf = make([]byte, length)
		}
		dst = cr.buf[:length]
	} else {
		dst = make([]byte, length)
	}
	if _, err := cr.f.ReadAt(dst, off); err != nil {
		return nil, false
	}
	return dst, true
}

func (cr *cacheReader) readString(off int64, n uint32) (string, bool) {
	b, ok := cr.readBytes(off, n)
	if !ok || len(b) == 0 {
		return "", ok
	}
	return string(b), true
}

type cacheWriter struct {
	dstPath string
	tmpPath string
	f       *os.File
	w       *bufio.Writer
	gen     uint64
	pos     int64
	scratch [8]byte
	copyBuf []byte
	entries []entry // metadata only; never retain extracted body strings
	closed  bool
}

func newCacheWriter(path string) (*cacheWriter, error) {
	if path == "" {
		return nil, errors.New("search: empty cache path")
	}
	if info, err := os.Lstat(path); err == nil && !info.Mode().IsRegular() {
		return nil, errors.New("search: cache target is not a regular file")
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	f, err := os.CreateTemp(dir, "."+filepath.Base(path)+".*.tmp")
	if err != nil {
		return nil, err
	}
	cw := &cacheWriter{
		dstPath: path,
		tmpPath: f.Name(),
		f:       f,
		w:       bufio.NewWriterSize(f, 256<<10),
		gen:     nextCacheGen(),
	}
	if _, err := cw.writeRawString(cacheMagic); err != nil {
		cw.abort()
		return nil, err
	}
	if err := cw.writeU32(cacheVersion); err != nil {
		cw.abort()
		return nil, err
	}
	if err := cw.writeU64(cw.gen); err != nil {
		cw.abort()
		return nil, err
	}
	if err := cw.writeU32(0); err != nil { // patched with final count in commit
		cw.abort()
		return nil, err
	}
	return cw, nil
}

func (cw *cacheWriter) abort() {
	if cw == nil || cw.closed {
		return
	}
	cw.closed = true
	if cw.f != nil {
		_ = cw.f.Close()
		cw.f = nil
	}
	if cw.tmpPath != "" {
		_ = os.Remove(cw.tmpPath)
	}
}

func (cw *cacheWriter) writeRawString(s string) (int, error) {
	n, err := cw.w.WriteString(s)
	cw.pos += int64(n)
	return n, err
}

func (cw *cacheWriter) writeBytes(b []byte) error {
	n, err := cw.w.Write(b)
	cw.pos += int64(n)
	return err
}

func (cw *cacheWriter) writeU32(v uint32) error {
	binary.LittleEndian.PutUint32(cw.scratch[:4], v)
	return cw.writeBytes(cw.scratch[:4])
}

func (cw *cacheWriter) writeU64(v uint64) error {
	binary.LittleEndian.PutUint64(cw.scratch[:], v)
	return cw.writeBytes(cw.scratch[:])
}

func (cw *cacheWriter) writeStr(s string) error {
	if uint64(len(s)) > uint64(^uint32(0)) {
		return errors.New("search: cache string too large")
	}
	if err := cw.writeU32(uint32(len(s))); err != nil {
		return err
	}
	_, err := cw.writeRawString(s)
	return err
}

func (cw *cacheWriter) writeStrSlice(items []string) error {
	if uint64(len(items)) > uint64(^uint32(0)) {
		return errors.New("search: cache slice too large")
	}
	if err := cw.writeU32(uint32(len(items))); err != nil {
		return err
	}
	for _, s := range items {
		if err := cw.writeStr(s); err != nil {
			return err
		}
	}
	return nil
}

// writeEntry writes one entry record and returns the byte offset and length of
// its text payload inside the cache file. When e.diskBacked is true, text bytes
// are streamed directly from src without allocating a Go string.
func (cw *cacheWriter) writeEntry(e *entry, text string, src *cacheReader) (textOff int64, textLen uint32, err error) {
	if e == nil {
		e = &entry{}
	}
	textOff, textLen, err = cw.writeText(e, text, src)
	if err != nil {
		return 0, 0, err
	}
	meta := *e
	meta.text = ""
	meta.textOff, meta.textLen = textOff, textLen
	if !e.metaReady && !e.diskBacked {
		meta.links, meta.tags = extractEntryMeta(text)
		meta.snippet = summarySnippet(text)
	}
	cw.entries = append(cw.entries, meta)
	return textOff, textLen, nil
}

func (cw *cacheWriter) writeMetadata(e *entry) error {
	for _, s := range []string{e.space, e.path, e.file, e.icon, e.snippet} {
		if err := cw.writeStr(s); err != nil {
			return err
		}
	}
	if err := cw.writeStrSlice(e.links); err != nil {
		return err
	}
	if err := cw.writeStrSlice(e.tags); err != nil {
		return err
	}
	if err := cw.writeStrSlice(e.propertyTags); err != nil {
		return err
	}
	if err := cw.writeU64(uint64(e.size)); err != nil {
		return err
	}
	if err := cw.writeU64(uint64(e.mod.Unix())); err != nil {
		return err
	}
	if err := cw.writeU32(uint32(e.mod.Nanosecond())); err != nil {
		return err
	}
	if err := cw.writeU64(uint64(e.textOff)); err != nil {
		return err
	}
	return cw.writeU32(e.textLen)
}

func (cw *cacheWriter) writeText(e *entry, text string, src *cacheReader) (textOff int64, textLen uint32, err error) {
	if e.diskBacked {
		textOff = cw.pos
		textLen = e.textLen
		if e.textLen == 0 {
			return textOff, 0, nil
		}
		if src == nil || src.f == nil || e.textOff < int64(cacheHeadLen) || e.textOff+int64(e.textLen) > src.size {
			return 0, 0, errInvalidCache
		}
		if cw.copyBuf == nil {
			cw.copyBuf = make([]byte, 256<<10)
		}
		rem := int64(e.textLen)
		off := e.textOff
		for rem > 0 {
			chunk := int64(len(cw.copyBuf))
			if rem < chunk {
				chunk = rem
			}
			buf := cw.copyBuf[:chunk]
			if _, err := src.f.ReadAt(buf, off); err != nil {
				return 0, 0, err
			}
			if err := cw.writeBytes(buf); err != nil {
				return 0, 0, err
			}
			off += chunk
			rem -= chunk
		}
		return textOff, textLen, nil
	}
	if uint64(len(text)) > uint64(^uint32(0)) {
		return 0, 0, errors.New("search: cache string too large")
	}
	textLen = uint32(len(text))
	textOff = cw.pos
	if _, err := cw.writeRawString(text); err != nil {
		return 0, 0, err
	}
	return textOff, textLen, nil
}

// commit finalizes the temp file and atomically renames it over dstPath.
// Any cacheReader on dstPath MUST be closed before calling commit to prevent
// deadlocks and Windows rename conflicts.
func (cw *cacheWriter) commit(count uint32) error {
	if cw == nil || cw.closed {
		return errors.New("search: cache writer closed")
	}
	metadataOffset := cw.pos
	for i := range cw.entries {
		if err := cw.writeMetadata(&cw.entries[i]); err != nil {
			cw.abort()
			return err
		}
	}
	if err := cw.writeU64(uint64(metadataOffset)); err != nil {
		cw.abort()
		return err
	}
	cw.entries = nil
	if err := cw.w.Flush(); err != nil {
		cw.abort()
		return err
	}
	if _, err := cw.f.Seek(int64(len(cacheMagic)+4+8), io.SeekStart); err != nil {
		cw.abort()
		return err
	}
	binary.LittleEndian.PutUint32(cw.scratch[:4], count)
	if _, err := cw.f.Write(cw.scratch[:4]); err != nil {
		cw.abort()
		return err
	}
	if err := cw.f.Sync(); err != nil {
		cw.abort()
		return err
	}
	if err := cw.f.Close(); err != nil {
		cw.f = nil
		cw.abort()
		return err
	}
	cw.f = nil
	cw.closed = true
	if err := os.Chmod(cw.tmpPath, 0o600); err != nil {
		_ = os.Remove(cw.tmpPath)
		return err
	}
	mu := cacheLockFor(cw.dstPath)
	mu.Lock()
	defer mu.Unlock()
	if err := os.Rename(cw.tmpPath, cw.dstPath); err != nil {
		_ = os.Remove(cw.tmpPath)
		return err
	}
	if f, err := os.Open(cw.dstPath); err == nil {
		writeListCache(cw.dstPath, f, cw.gen, count, metadataOffset, cw.pos-8)
		f.Close()
	}
	return nil
}

// A cache's list file holds its header and metadata alone, for the launch:
// opening a file waits for the antivirus to scan all of it whenever its
// verdict went stale, after every signature update, and the bodies make up
// nearly all of a large cache (a 50 MB cache took 6.6 s to open, its 0.6 MB
// of metadata none to speak of). Its layout is the cache's own header, the
// metadata as the cache has it, and the cache's metadata offset, which the
// body offsets are checked against. Bodies are read from the cache, whose
// generation the reads check, so a list file left behind by an older write
// only shows older metadata until the background refresh rewrites both.

// listCachePath is the list file of the cache at path.
func listCachePath(path string) string {
	return strings.TrimSuffix(path, filepath.Ext(path)) + ".list"
}

// writeListCache replaces the list file of the cache at path with the
// metadata [metaOff, metaEnd) of f, the cache, under the cache's lock. It
// removes a list file it cannot write, which would be stale.
func writeListCache(path string, f io.ReaderAt, gen uint64, count uint32, metaOff, metaEnd int64) {
	list := listCachePath(path)
	err := func() error {
		tmp, err := os.CreateTemp(filepath.Dir(list), "."+filepath.Base(list)+".*.tmp")
		if err != nil {
			return err
		}
		defer os.Remove(tmp.Name())
		var head [cacheHeadLen + 8]byte
		copy(head[:], cacheMagic)
		binary.LittleEndian.PutUint32(head[len(cacheMagic):], cacheVersion)
		binary.LittleEndian.PutUint64(head[len(cacheMagic)+4:], gen)
		binary.LittleEndian.PutUint32(head[len(cacheMagic)+12:], count)
		var tail [8]byte
		binary.LittleEndian.PutUint64(tail[:], uint64(metaOff))
		_, err = tmp.Write(head[:cacheHeadLen])
		if err == nil {
			_, err = io.Copy(tmp, io.NewSectionReader(f, metaOff, metaEnd-metaOff))
		}
		if err == nil {
			_, err = tmp.Write(tail[:])
		}
		if err == nil {
			err = tmp.Sync()
		}
		if cerr := tmp.Close(); err == nil {
			err = cerr
		}
		if err == nil {
			err = os.Chmod(tmp.Name(), 0o600)
		}
		if err == nil {
			err = os.Rename(tmp.Name(), list)
		}
		return err
	}()
	if err != nil {
		_ = os.Remove(list)
	}
}

// loadListCache reads the index of the cache at path from its list file,
// its text left on disk, without opening the cache itself.
func loadListCache(path string) (*Index, error) {
	list := listCachePath(path)
	info, err := os.Lstat(list)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errInvalidCache
	}
	f, err := os.Open(list)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return loadCache(path, f, info.Size(), true)
}

// SaveCache atomically writes the pure disk index snapshot to path with 0600
// permissions so private document text stays unreadable to other local users.
// Live unsaved overlays must never be passed to SaveCache.
func SaveCache(path string, ix *Index) error {
	if path == "" {
		return nil
	}
	cw, err := newCacheWriter(path)
	if err != nil {
		return err
	}
	var src *cacheReader
	if ix != nil && ix.cachePath != "" {
		src = openCacheReader(ix.cachePath, ix.cacheGen)
	}
	var count uint32
	if ix != nil {
		count = uint32(len(ix.order))
		for _, k := range ix.order {
			e := ix.entries[k]
			var txt string
			if e != nil {
				txt = e.text
			}
			if _, _, err := cw.writeEntry(e, txt, src); err != nil {
				src.close()
				cw.abort()
				return err
			}
		}
	}
	src.close()
	return cw.commit(count)
}

// LoadCache reads a previously saved disk index snapshot. Corrupt, symlinked,
// missing, or incompatible caches return an error so callers rebuild safely.
// For caches exceeding inlineTextBudget, extracted text stays on disk and is
// streamed on demand so large workspaces keep only compact metadata in RAM.
func LoadCache(path string) (*Index, error) {
	if path == "" {
		return nil, errInvalidCache
	}
	mu := cacheLockFor(path)
	mu.RLock()
	defer mu.RUnlock()

	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errInvalidCache
	}
	// A large cache keeps its text on disk: its list file has all the
	// launch reads (listCachePath).
	if info.Size() > inlineTextBudget {
		if ix, err := loadListCache(path); err == nil {
			return ix, nil
		}
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	ix, err := loadCache(path, f, info.Size(), false)
	if err == nil && ix.cachePath != "" && !ix.legacyCache {
		// A cache written before list files, or whose list file went
		// missing: the next launch need not open it.
		var head [cacheHeadLen]byte
		if _, err := f.ReadAt(head[:], 0); err == nil {
			if off, err := cacheMetadataOffset(f, info.Size()); err == nil {
				writeListCache(path, f, ix.cacheGen, binary.LittleEndian.Uint32(head[len(cacheMagic)+12:]), off, info.Size()-8)
			}
		}
	}
	return ix, err
}

// cacheSource keeps byte accounting testable without substituting the parser.
type cacheSource interface {
	io.Reader
	io.ReaderAt
	io.Seeker
}

// loadCache parses the cache at path from f, of size bytes; list reports
// that f is the cache's list file, whose text stays in the cache.
func loadCache(path string, f cacheSource, size int64, list bool) (*Index, error) {
	if size < int64(cacheHeadLen) {
		return nil, errInvalidCache
	}
	// Read the header exactly: buffering here would prefetch the first bodies
	// before we can seek to the metadata required by the first frame.
	var head [cacheHeadLen]byte
	if _, err := io.ReadFull(f, head[:]); err != nil || string(head[:len(cacheMagic)]) != cacheMagic {
		return nil, errInvalidCache
	}
	ver := binary.LittleEndian.Uint32(head[len(cacheMagic):])
	if ver < legacyCacheVersion || ver > cacheVersion {
		return nil, errInvalidCache
	}
	gen := binary.LittleEndian.Uint64(head[len(cacheMagic)+4:])
	count := binary.LittleEndian.Uint32(head[len(cacheMagic)+12:])
	if list && ver < compactCacheVersion {
		return nil, errInvalidCache
	}
	diskMode := list || size > inlineTextBudget
	read := int64(cacheHeadLen)
	bodyEnd := size
	var inlineBodies []byte
	minRecord := uint64(cacheMinRec)
	if list {
		// The trailer is the cache's metadata offset, the end of its bodies.
		if size < int64(cacheHeadLen+8) {
			return nil, errInvalidCache
		}
		var tail [8]byte
		if _, err := f.ReadAt(tail[:], size-8); err != nil {
			return nil, err
		}
		bodyEnd = int64(binary.LittleEndian.Uint64(tail[:]))
		if bodyEnd < int64(cacheHeadLen) {
			return nil, errInvalidCache
		}
		size -= 8
		minRecord += 4 + 8
		if _, err := f.Seek(read, io.SeekStart); err != nil {
			return nil, err
		}
	} else if ver >= compactCacheVersion {
		var err error
		bodyEnd, err = cacheMetadataOffset(f, size)
		if err != nil {
			return nil, err
		}
		read, size = bodyEnd, size-8
		minRecord += 4 + 8 // preview length and body offset
		if _, err := f.Seek(read, io.SeekStart); err != nil {
			return nil, err
		}
	}
	if uint64(count)*minRecord > uint64(size-read) {
		return nil, errInvalidCache
	}
	if ver >= compactCacheVersion && !diskMode && bodyEnd > int64(cacheHeadLen) {
		// Small snapshots keep text in memory. Read the bounded body region
		// once instead of issuing a separate disk call for every short note.
		inlineBodies = make([]byte, bodyEnd-int64(cacheHeadLen))
		if _, err := f.ReadAt(inlineBodies, int64(cacheHeadLen)); err != nil {
			return nil, errInvalidCache
		}
	}
	r := bufio.NewReaderSize(io.LimitReader(f, size-read), 256<<10)
	readInto := func(dst []byte) bool {
		if int64(len(dst)) > size-read {
			return false
		}
		if _, err := io.ReadFull(r, dst); err != nil {
			return false
		}
		read += int64(len(dst))
		return true
	}
	skipBytes := func(n int64) bool {
		if n < 0 || n > size-read {
			return false
		}
		if n == 0 {
			return true
		}
		if int64(r.Buffered()) >= n || n <= 64<<10 {
			if _, err := r.Discard(int(n)); err != nil {
				return false
			}
			read += n
			return true
		}
		read += n
		if _, err := f.Seek(read, io.SeekStart); err != nil {
			return false
		}
		r.Reset(f)
		return true
	}

	var fixedBuf [20]byte
	var preview [summaryPrefixBytes]byte
	const maxReuseBuf = 256 << 10
	var strBuf []byte
	readStr := func() (string, bool) {
		if !readInto(fixedBuf[:4]) {
			return "", false
		}
		n := int(binary.LittleEndian.Uint32(fixedBuf[:4]))
		if n < 0 || int64(n) > size-read {
			return "", false
		}
		if n == 0 {
			return "", true
		}
		var dst []byte
		if n <= maxReuseBuf {
			if cap(strBuf) < n {
				strBuf = make([]byte, n)
			}
			dst = strBuf[:n]
		} else {
			dst = make([]byte, n)
		}
		if !readInto(dst) {
			return "", false
		}
		return string(dst), true
	}
	readStrSlice := func() ([]string, bool) {
		if !readInto(fixedBuf[:4]) {
			return nil, false
		}
		n := binary.LittleEndian.Uint32(fixedBuf[:4])
		if n == 0 {
			return nil, true
		}
		if uint64(n)*4 > uint64(size-read) {
			return nil, false
		}
		out := make([]string, n)
		for i := range out {
			s, ok := readStr()
			if !ok {
				return nil, false
			}
			out[i] = s
		}
		return out, true
	}

	ix := &Index{
		entries:     make(map[key]*entry, count),
		order:       make([]key, 0, count),
		links:       &linkIndex{},
		legacyCache: ver < cacheVersion,
	}
	if diskMode {
		ix.cachePath = path
		ix.cacheGen = gen
	}
	nextBody := int64(cacheHeadLen)
	for i := uint32(0); i < count; i++ {
		space, ok1 := readStr()
		relPath, ok2 := readStr()
		file, ok3 := readStr()
		icon, ok4 := readStr()
		var text, snippet string
		if ver >= compactCacheVersion {
			var ok bool
			snippet, ok = readStr()
			if !ok {
				return nil, errInvalidCache
			}
		}
		links, ok5 := readStrSlice()
		tags, ok6 := readStrSlice()
		propertyTags, ok7 := readStrSlice()
		okMeta := readInto(fixedBuf[:20])
		if !ok1 || !ok2 || !ok3 || !ok4 || !ok5 || !ok6 || !ok7 || !okMeta {
			return nil, errInvalidCache
		}
		entrySize := int64(binary.LittleEndian.Uint64(fixedBuf[:8]))
		modSec := int64(binary.LittleEndian.Uint64(fixedBuf[8:16]))
		modNsec := int32(binary.LittleEndian.Uint32(fixedBuf[16:20]))
		if ver >= compactCacheVersion {
			if !readInto(fixedBuf[:8]) || binary.LittleEndian.Uint64(fixedBuf[:8]) != uint64(nextBody) {
				return nil, errInvalidCache
			}
		}
		if !readInto(fixedBuf[:4]) {
			return nil, errInvalidCache
		}
		textLen := binary.LittleEndian.Uint32(fixedBuf[:4])
		if ver == legacyCacheVersion && int64(textLen) > size-read {
			return nil, errInvalidCache
		}
		textOff := read
		if ver >= compactCacheVersion {
			textOff = nextBody
			if int64(textLen) > bodyEnd-nextBody {
				return nil, errInvalidCache
			}
			nextBody += int64(textLen)
			if !diskMode && textLen > 0 {
				text = string(inlineBodies[textOff-int64(cacheHeadLen) : nextBody-int64(cacheHeadLen)])
			}
		} else if diskMode {
			// Legacy records interleave previews with bodies; retain compatibility
			// until the background refresh writes compact metadata once.
			n := min(textLen, summaryPrefixBytes)
			if !readInto(preview[:n]) || !skipBytes(int64(textLen-n)) {
				return nil, errInvalidCache
			}
			snippet = summarySnippet(string(preview[:n]))
		} else if textLen > 0 {
			var dst []byte
			if int(textLen) <= maxReuseBuf {
				if cap(strBuf) < int(textLen) {
					strBuf = make([]byte, textLen)
				}
				dst = strBuf[:textLen]
			} else {
				dst = make([]byte, textLen)
			}
			if !readInto(dst) {
				return nil, errInvalidCache
			}
			text = string(dst)
			snippet = summarySnippet(text)
		}
		if space == "" || relPath == "" {
			continue
		}
		k := key{space, relPath}
		if _, dup := ix.entries[k]; dup {
			continue
		}
		e := &entry{
			file:         file,
			text:         text,
			snippet:      snippet,
			icon:         icon,
			links:        links,
			tags:         tags,
			propertyTags: propertyTags,
			refreshTags:  ver < cacheVersion && (vault.IsMarkdown(relPath) || vault.IsDatabase(relPath) || strings.EqualFold(filepath.Ext(relPath), ".arcmd")),
			diskBacked:   diskMode,
			metaReady:    true,
			textOff:      textOff,
			textLen:      textLen,
			size:         entrySize,
			mod:          time.Unix(modSec, int64(modNsec)),
			space:        space,
			path:         relPath,
		}
		if !diskMode {
			e.textOff = 0
		}
		ix.entries[k] = e
		ix.order = append(ix.order, k)
		ix.totalText += int64(textLen)
	}
	if read != size || ver >= compactCacheVersion && nextBody != bodyEnd {
		return nil, errInvalidCache
	}
	return ix, nil
}
