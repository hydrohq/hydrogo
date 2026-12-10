package media

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"unicode"

	_ "golang.org/x/image/webp"
)

var (
	ErrUploaderRequired        = errors.New("uploader is required")
	ErrUploaderUnavailable     = errors.New("uploader is unavailable")
	ErrFileTooLarge            = errors.New("file exceeds maximum allowed size")
	ErrDisallowedMimeType      = errors.New("disallowed file mime type")
	ErrInvalidImageData        = errors.New("corrupt or invalid image payload")
	ErrImageTooLarge           = errors.New("image dimensions exceed maximum allowed pixels")
	ErrImageDimensionsExceeded = ErrImageTooLarge
	ErrInvalidVisibility       = errors.New("invalid media visibility")
	ErrAssetState              = errors.New("invalid media asset state")
)

const (
	MaxImageWidth        = 8192
	MaxImageHeight       = 8192
	MaxImagePixels       = 40_000_000
	VisibilityPrivate    = "private"
	VisibilityPublic     = "public"
	maxUploadConcurrency = 1024
)

type Asset struct {
	ID               string   `json:"id"`
	StorageKey       string   `json:"storage_key"`
	OriginalFilename string   `json:"original_filename"`
	MimeType         string   `json:"mime_type"`
	SizeBytes        int64    `json:"size_bytes"`
	Width            int      `json:"width"`
	Height           int      `json:"height"`
	Visibility       string   `json:"visibility"`
	Status           string   `json:"status"`
	BlurHash         string   `json:"blur_hash,omitempty"`
	FocalX           float64  `json:"focal_x"`
	FocalY           float64  `json:"focal_y"`
	DominantColors   []string `json:"dominant_colors,omitempty"`
	FolderID         string   `json:"folder_id,omitempty"`
	Tags             []string `json:"tags,omitempty"`
}

var AllowedMimeTypes = map[string]string{
	"image/jpeg":      ".jpg",
	"image/png":       ".png",
	"image/webp":      ".webp",
	"image/svg+xml":   ".svg",
	"video/mp4":       ".mp4",
	"video/webm":      ".webm",
	"video/quicktime": ".mov",
}

type UploadResult struct {
	ID             string   `json:"id"`
	Filename       string   `json:"filename"`
	StoragePath    string   `json:"storage_path"`
	MimeType       string   `json:"mime_type"`
	SizeBytes      int64    `json:"size_bytes"`
	Width          int      `json:"width,omitempty"`
	Height         int      `json:"height,omitempty"`
	BlurHash       string   `json:"blur_hash,omitempty"`
	DominantColors []string `json:"dominant_colors,omitempty"`
	FolderID       string   `json:"folder_id,omitempty"`
	// Created is true only when this upload wrote a new content file. A
	// duplicate upload reuses the existing immutable object and must never
	// remove it when a later quota check rejects the request.
	Created bool     `json:"-"`
	Tags    []string `json:"tags,omitempty"`
	// lease counts this request as an in-flight holder of the shared content
	// file. storeUpload must release it exactly once.
	lease *contentLease
}

type Uploader struct {
	StorageDir string
	MaxBytes   int64
	MaxPixels  int64
	QuotaGuard interface{ Check(string, int64) error }
	slots      chan struct{}
}

func NewUploader(storageDir string, maxBytes int64) (*Uploader, error) {
	return NewUploaderWithConcurrency(storageDir, maxBytes, 1)
}

// NewUploaderWithConcurrency creates an uploader with bounded disk/CPU work.
// The limit covers the complete temporary-file, hashing and image validation
// lifecycle of each upload.
func NewUploaderWithConcurrency(storageDir string, maxBytes int64, maxConcurrent int) (*Uploader, error) {
	if strings.TrimSpace(storageDir) == "" {
		return nil, errors.New("media storage directory is required")
	}
	if maxBytes <= 0 {
		maxBytes = 10 << 20 // 10 MB default
	}
	if maxBytes == 1<<63-1 {
		return nil, errors.New("maximum upload size is too large")
	}
	if maxConcurrent <= 0 {
		maxConcurrent = 1
	}
	if maxConcurrent > maxUploadConcurrency {
		return nil, fmt.Errorf("maximum upload concurrency is %d", maxUploadConcurrency)
	}
	if err := os.MkdirAll(storageDir, 0750); err != nil {
		return nil, fmt.Errorf("failed to create storage directory: %w", err)
	}
	info, err := os.Lstat(storageDir)
	if err != nil {
		return nil, fmt.Errorf("failed to inspect storage directory: %w", err)
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		return nil, errors.New("media storage directory must be a real directory")
	}
	return &Uploader{
		StorageDir: storageDir,
		MaxBytes:   maxBytes,
		MaxPixels:  40_000_000,
		slots:      make(chan struct{}, maxConcurrent),
	}, nil
}

func (u *Uploader) Save(r io.Reader, originalFilename string) (*UploadResult, error) {
	return u.SaveContext(context.Background(), r, originalFilename)
}

func (u *Uploader) SaveContext(ctx context.Context, r io.Reader, originalFilename string) (*UploadResult, error) {
	return u.saveContext(ctx, r, originalFilename, u.MaxBytes)
}

// SaveDocumentContext applies a bounded document limit without reducing the
// configured limit for images and video.
func (u *Uploader) SaveDocumentContext(ctx context.Context, r io.Reader, filename string, maxBytes int64) (*UploadResult, error) {
	if u == nil {
		return nil, ErrUploaderRequired
	}
	if !isDocumentFilename(filename) || maxBytes <= 0 {
		return nil, ErrInvalidDocument
	}
	if maxBytes > u.MaxBytes {
		maxBytes = u.MaxBytes
	}
	return u.saveContext(ctx, r, filename, maxBytes)
}

func (u *Uploader) saveContext(ctx context.Context, r io.Reader, originalFilename string, maxBytes int64) (*UploadResult, error) {
	if u == nil {
		return nil, ErrUploaderRequired
	}
	if strings.TrimSpace(u.StorageDir) == "" || maxBytes <= 0 || u.MaxPixels <= 0 {
		return nil, ErrUploaderUnavailable
	}
	if r == nil {
		return nil, errors.New("upload reader is required")
	}
	if err := validateUploadFilename(originalFilename); err != nil {
		return nil, err
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := u.acquire(ctx); err != nil {
		return nil, err
	}
	defer u.release()
	if u.QuotaGuard != nil {
		if err := u.QuotaGuard.Check(u.StorageDir, maxBytes); err != nil {
			return nil, err
		}
	}

	// 1. Create a bounded reader
	lr := &io.LimitedReader{R: r, N: maxBytes + 1}

	// 2. Read initial 512 bytes for MIME detection
	header := make([]byte, 512)
	n, err := io.ReadFull(lr, header)
	if err != nil && err != io.EOF && err != io.ErrUnexpectedEOF {
		return nil, fmt.Errorf("failed reading file header: %w", err)
	}
	header = header[:n]

	detectedMime := http.DetectContentType(header)
	// Strip parameters like charset
	if idx := strings.Index(detectedMime, ";"); idx != -1 {
		detectedMime = strings.TrimSpace(detectedMime[:idx])
	}

	if strings.EqualFold(path.Ext(originalFilename), ".svg") && ValidateMagicBytes("image/svg+xml", header) {
		detectedMime = "image/svg+xml"
	}

	var ext string
	document := isDocumentFilename(originalFilename)
	if document {
		detectedMime = ContentTypeForDocument(originalFilename)
		ext = path.Ext(strings.ToLower(originalFilename))
		if err := ValidateDocument(originalFilename, header, maxBytes); err != nil {
			return nil, ErrInvalidDocument
		}
	} else {
		targetExt, allowed := AllowedMimeTypes[detectedMime]
		if !allowed {
			return nil, fmt.Errorf("%w: %s", ErrDisallowedMimeType, detectedMime)
		}
		if !ValidateMagicBytes(detectedMime, header) {
			return nil, fmt.Errorf("%w: magic byte signature mismatch for %s", ErrDisallowedMimeType, detectedMime)
		}
		if !matchesExtension(detectedMime, originalFilename) {
			return nil, fmt.Errorf("%w: extension %s does not match mime %s", ErrDisallowedMimeType, path.Ext(originalFilename), detectedMime)
		}
		ext = targetExt
	}

	// 3. Write to a temporary file while hashing SHA256
	tempFile, err := os.CreateTemp(u.StorageDir, "upload-*")
	if err != nil {
		return nil, fmt.Errorf("failed to create temp upload file: %w", err)
	}
	defer func() {
		_ = tempFile.Close()
		_ = os.Remove(tempFile.Name()) // remove if not renamed
	}()

	hasher := sha256.New()
	multiWriter := io.MultiWriter(tempFile, hasher)

	// Write the initial header
	if _, err := multiWriter.Write(header); err != nil {
		return nil, err
	}

	// Stream the remaining body
	written, err := io.Copy(multiWriter, lr)
	if err != nil {
		return nil, err
	}

	totalSize := int64(len(header)) + written
	if totalSize > maxBytes {
		return nil, ErrFileTooLarge
	}

	// 4. Verify image dimensions if image
	var width, height int
	var blurHash string
	var dominantColors []string
	if detectedMime == "image/svg+xml" {
		sanitizedPath, err := sanitizeSVGFile(tempFile.Name(), u.StorageDir, maxBytes)
		if err != nil {
			return nil, fmt.Errorf("sanitize SVG: %w", err)
		}
		originalPath := tempFile.Name()
		if err := tempFile.Close(); err != nil {
			_ = os.Remove(sanitizedPath)
			return nil, err
		}
		if err := replaceSanitizedFile(originalPath, sanitizedPath); err != nil {
			_ = os.Remove(sanitizedPath)
			return nil, err
		}
		tempFile, err = os.OpenFile(originalPath, os.O_RDWR, 0) // #nosec G304 -- path of a temporary file this upload created (os.CreateTemp) or just stored
		if err != nil {
			return nil, err
		}
		hasher = sha256.New()
		totalSize, err = io.Copy(hasher, tempFile)
		if err != nil {
			return nil, err
		}
		if totalSize > maxBytes {
			return nil, ErrFileTooLarge
		}
		if _, err := tempFile.Seek(0, io.SeekStart); err != nil {
			return nil, err
		}
	} else if strings.HasPrefix(detectedMime, "image/") {
		if _, err := tempFile.Seek(0, io.SeekStart); err != nil {
			return nil, err
		}
		imgConfig, _, err := image.DecodeConfig(tempFile)
		if err != nil {
			return nil, fmt.Errorf("%w: %v", ErrInvalidImageData, err)
		}
		width, height = imgConfig.Width, imgConfig.Height
		if err := validateImageDimensions(width, height, u.MaxPixels); err != nil {
			return nil, err
		}
		// DecodeConfig validates only the image header. Decode the complete
		// payload as well so truncated or malformed compressed data cannot be
		// accepted into immutable storage and fail later when it is served.
		if _, err := tempFile.Seek(0, io.SeekStart); err != nil {
			return nil, err
		}
		decoded, _, err := image.Decode(tempFile)
		if err != nil {
			return nil, fmt.Errorf("%w: %v", ErrInvalidImageData, err)
		}
		bounds := decoded.Bounds()
		if bounds.Dx() != width || bounds.Dy() != height {
			return nil, ErrInvalidImageData
		}
		blurHash, _ = BlurHash(decoded, 4, 3)
		dominantColors = DominantColors(decoded, 5)
		sanitizedPath, changed, err := stripImageMetadata(tempFile.Name(), u.StorageDir, detectedMime)
		if err != nil {
			return nil, fmt.Errorf("sanitize image metadata: %w", err)
		}
		if changed {
			originalPath := tempFile.Name()
			if err := tempFile.Close(); err != nil {
				_ = os.Remove(sanitizedPath)
				return nil, err
			}
			if err := replaceSanitizedFile(originalPath, sanitizedPath); err != nil {
				_ = os.Remove(sanitizedPath)
				return nil, err
			}
			tempFile, err = os.OpenFile(originalPath, os.O_RDWR, 0) // #nosec G304 -- path of a temporary file this upload created (os.CreateTemp) or just stored
			if err != nil {
				return nil, err
			}
			hasher = sha256.New()
			totalSize, err = io.Copy(hasher, tempFile)
			if err != nil {
				return nil, err
			}
			if totalSize > maxBytes {
				return nil, ErrFileTooLarge
			}
			if _, err := tempFile.Seek(0, io.SeekStart); err != nil {
				return nil, err
			}
		}
	}
	if document {
		if _, err := tempFile.Seek(0, io.SeekStart); err != nil {
			return nil, err
		}
		payload, err := io.ReadAll(io.LimitReader(tempFile, maxBytes+1))
		if err != nil {
			return nil, err
		}
		if err := ValidateDocument(originalFilename, payload, maxBytes); err != nil {
			return nil, err
		}
	}

	if err := tempFile.Sync(); err != nil {
		return nil, fmt.Errorf("failed syncing uploaded file: %w", err)
	}
	if err := tempFile.Close(); err != nil {
		return nil, fmt.Errorf("failed closing uploaded file: %w", err)
	}

	// 5. Finalize storage with content hash
	hashHex := hex.EncodeToString(hasher.Sum(nil))
	finalFilename := hashHex + ext
	finalPath := filepath.Join(u.StorageDir, finalFilename)

	// Publish atomically with a hard link: only one concurrent upload of the
	// same bytes can create the content-addressed path. Losers reuse the winner's
	// immutable file and must never remove it. The per-key lock makes publish
	// and lease-retain one step, so a failure cleanup in another request cannot
	// delete the file between them.
	publish := contentKeyLock(hashHex)
	publish.Lock()
	defer publish.Unlock()
	created := false
	if err := os.Link(tempFile.Name(), finalPath); err != nil {
		if !errors.Is(err, os.ErrExist) {
			return nil, fmt.Errorf("failed publishing uploaded file: %w", err)
		}
		info, statErr := os.Lstat(finalPath)
		if statErr != nil {
			return nil, fmt.Errorf("inspect existing media file: %w", statErr)
		}
		if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
			return nil, errors.New("existing media path is not a regular file")
		}
		if existingHash, hashErr := fileSHA256(finalPath); hashErr != nil || existingHash != hashHex {
			return nil, errors.New("existing media content hash mismatch")
		}
	} else {
		created = true
	}

	result := &UploadResult{
		ID:             hashHex,
		Filename:       safeOriginalFilename(originalFilename),
		StoragePath:    finalPath,
		MimeType:       detectedMime,
		SizeBytes:      totalSize,
		Width:          width,
		Height:         height,
		BlurHash:       blurHash,
		DominantColors: dominantColors,
		Created:        created,
	}
	result.lease = retainContentLease(result.ID)
	return result, nil
}

func safeOriginalFilename(value string) string {
	value = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, strings.TrimSpace(value))
	value = strings.ReplaceAll(value, "\\", "/")
	name := path.Base(value)
	if name == "." || name == "/" || name == "" {
		return "unnamed"
	}
	return NormalizeFilename(name)
}

func validateUploadFilename(value string) error {
	name := strings.ToLower(path.Base(strings.ReplaceAll(strings.TrimSpace(value), "\\", "/")))
	blocked := map[string]struct{}{"php": {}, "phtml": {}, "phar": {}, "asp": {}, "aspx": {}, "jsp": {}, "cgi": {}, "sh": {}, "bash": {}, "exe": {}, "dll": {}, "com": {}, "bat": {}, "cmd": {}, "scr": {}, "ps1": {}}
	for _, extension := range strings.Split(name, ".")[1:] {
		if _, exists := blocked[strings.TrimSpace(extension)]; exists {
			return ErrDisallowedMimeType
		}
	}
	return nil
}

func (u *Uploader) acquire(ctx context.Context) error {
	if u.slots == nil {
		return nil
	}
	select {
	case u.slots <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (u *Uploader) release() {
	if u.slots != nil {
		<-u.slots
	}
}

func validateImageDimensions(width, height int, maxPixels int64) error {
	if width <= 0 || height <= 0 {
		return ErrInvalidImageData
	}
	if width > MaxImageWidth || height > MaxImageHeight {
		return ErrImageDimensionsExceeded
	}
	if maxPixels <= 0 {
		maxPixels = MaxImagePixels
	}
	if int64(width) > maxPixels/int64(height) {
		return ErrImageDimensionsExceeded
	}
	return nil
}

// ValidateMagicBytes verifies file signatures using authoritative magic bytes.
func ValidateMagicBytes(mimeType string, data []byte) bool {
	switch mimeType {
	case "image/jpeg":
		return len(data) >= 3 && data[0] == 0xFF && data[1] == 0xD8 && data[2] == 0xFF
	case "image/png":
		return len(data) >= 8 && bytes.Equal(data[:8], []byte{0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A})
	case "image/webp":
		return len(data) >= 12 && bytes.Equal(data[:4], []byte("RIFF")) && bytes.Equal(data[8:12], []byte("WEBP"))
	case "image/gif":
		return len(data) >= 6 && (bytes.Equal(data[:6], []byte("GIF87a")) || bytes.Equal(data[:6], []byte("GIF89a")))
	case "image/svg+xml":
		trimmed := bytes.TrimSpace(data)
		return bytes.HasPrefix(trimmed, []byte("<?xml")) || bytes.HasPrefix(trimmed, []byte("<svg"))
	case "video/mp4", "video/quicktime":
		return len(data) >= 8 && (bytes.Equal(data[4:8], []byte("ftyp")) || bytes.Equal(data[4:8], []byte("moov")))
	case "video/webm":
		return len(data) >= 4 && bytes.Equal(data[:4], []byte{0x1A, 0x45, 0xDF, 0xA3})
	}
	return false
}

func matchesExtension(mimeType, filename string) bool {
	ext := strings.ToLower(path.Ext(filename))
	switch mimeType {
	case "image/jpeg":
		return ext == ".jpg" || ext == ".jpeg"
	case "image/png":
		return ext == ".png"
	case "image/webp":
		return ext == ".webp"
	case "image/gif":
		return ext == ".gif"
	case "image/svg+xml":
		return ext == ".svg"
	case "video/mp4":
		return ext == ".mp4"
	case "video/webm":
		return ext == ".webm"
	case "video/quicktime":
		return ext == ".mov"
	}
	return false
}

func fileSHA256(path string) (string, error) {
	file, err := os.Open(path) // #nosec G304 -- path of a temporary file this upload created (os.CreateTemp) or just stored
	if err != nil {
		return "", err
	}
	defer file.Close()
	hasher := sha256.New()
	if _, err := io.Copy(hasher, file); err != nil {
		return "", err
	}
	return hex.EncodeToString(hasher.Sum(nil)), nil
}
