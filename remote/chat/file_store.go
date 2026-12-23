package chat

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/tingly-dev/tingly-box/imbot/core"
)

const (
	DefaultMaxImageSize = 25 * 1024 * 1024 // 25MB
	DefaultMaxDocSize   = 50 * 1024 * 1024 // 50MB
)

// AllowedMIMETypes lists supported file types
var AllowedMIMETypes = map[string]string{
	// Images
	"image/jpeg": "image",
	"image/png":  "image",
	"image/gif":  "image",
	"image/webp": "image",
	// Documents
	"application/pdf": "document",
	"text/plain":      "document",
	"text/markdown":   "document",
	"text/csv":        "document",
	// Word
	"application/msword": "document",
	"application/vnd.openxmlformats-officedocument.wordprocessingml.document": "document",
	// Excel
	"application/vnd.ms-excel": "document",
	"application/vnd.openxmlformats-officedocument.spreadsheetml.sheet": "document",
}

// FileStore handles project-based file storage for bot media
type FileStore struct {
	maxImageSize  int64
	maxDocSize    int64
	httpClient    *http.Client
	telegramToken string // For resolving Telegram file URLs
}

// NewFileStore creates a new file store with default limits
func NewFileStore() *FileStore {
	return &FileStore{
		maxImageSize: DefaultMaxImageSize,
		maxDocSize:   DefaultMaxDocSize,
		httpClient: &http.Client{
			Timeout: 60 * time.Second,
		},
	}
}

// NewFileStoreWithProxy creates a new file store with proxy support
func NewFileStoreWithProxy(proxyURL string) (*FileStore, error) {
	httpClient := &http.Client{
		Timeout: 60 * time.Second,
	}

	if proxyURL != "" {
		proxyParsed, err := url.Parse(proxyURL)
		if err != nil {
			return nil, fmt.Errorf("invalid proxy URL: %w", err)
		}
		transport := &http.Transport{
			Proxy: http.ProxyURL(proxyParsed),
			TLSClientConfig: &tls.Config{
				InsecureSkipVerify: false,
			},
		}
		httpClient.Transport = transport
	}

	return &FileStore{
		maxImageSize: DefaultMaxImageSize,
		maxDocSize:   DefaultMaxDocSize,
		httpClient:   httpClient,
	}, nil
}

// SetTelegramToken sets the Telegram bot token for resolving file URLs
func (s *FileStore) SetTelegramToken(token string) {
	s.telegramToken = token
}

// StoredFile represents a stored file
type StoredFile struct {
	Path     string // Full path: {projectPath}/.agent/{filename}
	RelPath  string // Relative path for agent: .agent/{filename}
	URL      string // Original URL
	Filename string
	Size     int64
	MimeType string
}

// TelegramFile represents the response from Telegram's getFile API
type TelegramFile struct {
	Ok     bool `json:"ok"`
	Result struct {
		FileID   string `json:"file_id"`
		FileSize int    `json:"file_size"`
		FilePath string `json:"file_path"`
	} `json:"result"`
}

// resolveTelegramFileURL resolves a Telegram file ID to a download URL
func (s *FileStore) resolveTelegramFileURL(ctx context.Context, tgFileURL string) (string, error) {
	if !strings.HasPrefix(tgFileURL, "tgfile://") {
		return tgFileURL, nil
	}

	if s.telegramToken == "" {
		return "", fmt.Errorf("Telegram token not set, cannot resolve file URL")
	}

	fileID := strings.TrimPrefix(tgFileURL, "tgfile://")
	apiURL := fmt.Sprintf("https://api.telegram.org/bot%s/getFile", s.telegramToken)

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, apiURL, nil)
	if err != nil {
		return "", fmt.Errorf("failed to create request: %w", err)
	}

	// Add file_id parameter
	q := req.URL.Query()
	q.Add("file_id", fileID)
	req.URL.RawQuery = q.Encode()

	resp, err := s.httpClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("failed to get file info: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("failed to get file info: status %d", resp.StatusCode)
	}

	var tf TelegramFile
	if err := json.NewDecoder(resp.Body).Decode(&tf); err != nil {
		return "", fmt.Errorf("failed to decode response: %w", err)
	}

	if !tf.Ok || tf.Result.FilePath == "" {
		return "", fmt.Errorf("file not found")
	}

	// Return the full download URL
	return fmt.Sprintf("https://api.telegram.org/file/bot%s/%s", s.telegramToken, tf.Result.FilePath), nil
}

// DownloadFile downloads a file from an http(s) or tgfile:// URL into dir.
// It is SaveAttachment for an attachment that is only a URL.
func (s *FileStore) DownloadFile(ctx context.Context, dir, url, mimeType, name string) (*StoredFile, error) {
	return s.SaveAttachment(ctx, dir, core.MediaAttachment{URL: url, MimeType: mimeType, Filename: name}, nil)
}

// UnsupportedTypeError is a file whose type the chat does not take.
type UnsupportedTypeError struct{ Kind string }

func (e *UnsupportedTypeError) Error() string { return "unsupported file type: " + e.Kind }

// SaveAttachment stores one inbound attachment in dir and returns where. The
// bytes come from dl when the bot has one (a platform whose attachments carry
// a key, a token-guarded link or encrypted bytes; see core.MediaDownloader),
// else from a GET of the attachment's http(s) or tgfile:// URL.
//
// The type is the one the attachment declares, else its file name's, else
// what the download says, else what the bytes show; a type the chat does not
// take is an *UnsupportedTypeError, found before downloading when declared.
// The size limit is checked against the announced length first and the bytes
// read always, so a platform that announces nothing cannot exceed it.
func (s *FileStore) SaveAttachment(ctx context.Context, dir string, att core.MediaAttachment, dl core.MediaDownloader) (*StoredFile, error) {
	mimeType := baseMimeType(att.MimeType)
	if mimeType == "" || mimeType == "application/octet-stream" {
		if byName := core.MimeTypeByFilename(att.Filename); byName != "" {
			mimeType = byName
		}
	}
	if mimeType != "" && mimeType != "application/octet-stream" && !s.IsAllowedType(mimeType) {
		return nil, &UnsupportedTypeError{Kind: mimeType}
	}
	if att.Size > 0 && mimeType != "" && !s.IsAllowedSize(mimeType, att.Size) {
		return nil, s.tooLarge(mimeType, att.Size)
	}

	src, err := s.open(ctx, att, dl)
	if err != nil {
		return nil, err
	}
	defer src.Body.Close()

	name := att.Filename
	if name == "" {
		name = src.Filename
	}
	if mimeType == "" || mimeType == "application/octet-stream" {
		if t := baseMimeType(src.MimeType); t != "" && t != "application/octet-stream" {
			mimeType = t
		} else if byName := core.MimeTypeByFilename(name); byName != "" {
			mimeType = byName
		}
	}

	// The name depends on the first bytes (an extension for a name that has
	// none), and so does the type when nothing declared one: read them first.
	head := make([]byte, 512)
	n, err := io.ReadFull(src.Body, head)
	if err != nil && err != io.EOF && err != io.ErrUnexpectedEOF {
		return nil, err
	}
	head = head[:n]
	if mimeType == "" || mimeType == "application/octet-stream" {
		mimeType = baseMimeType(http.DetectContentType(head))
	}
	if !s.IsAllowedType(mimeType) {
		kind := mimeType
		if name != "" {
			kind = name + " (" + mimeType + ")"
		}
		return nil, &UnsupportedTypeError{Kind: kind}
	}
	limit := s.maxSize(mimeType)
	if src.Size > limit {
		return nil, s.tooLarge(mimeType, src.Size)
	}

	downloadDir := s.GetDownloadDir(dir)
	if err := os.MkdirAll(downloadDir, 0755); err != nil {
		return nil, fmt.Errorf("failed to create download directory: %w", err)
	}
	file, filename, err := createExclusive(downloadDir, chooseFileName(name, src.ContentDisposition, mimeType, head, time.Now()))
	if err != nil {
		return nil, fmt.Errorf("failed to create file: %w", err)
	}
	defer file.Close()
	filePath := file.Name()

	written, err := file.Write(head)
	if err == nil {
		var rest int64
		rest, err = io.Copy(file, io.LimitReader(src.Body, limit-int64(written)+1))
		written += int(rest)
	}
	if err != nil {
		os.Remove(filePath)
		return nil, fmt.Errorf("failed to write file: %w", err)
	}
	if int64(written) > limit {
		os.Remove(filePath)
		return nil, s.tooLarge(mimeType, int64(written))
	}

	return &StoredFile{
		Path:     filePath,
		RelPath:  filepath.Join(".agent", filename),
		URL:      att.URL,
		Filename: filename,
		Size:     int64(written),
		MimeType: mimeType,
	}, nil
}

// source is an attachment being downloaded.
type source struct {
	Body               io.ReadCloser
	MimeType           string
	Filename           string
	ContentDisposition string
	Size               int64
}

// open starts an attachment's download: through dl when given, else a GET of
// its URL. A URL that is neither http(s) nor tgfile:// (a bare platform key)
// is an error that says the platform's files cannot be downloaded, rather
// than whatever the HTTP client makes of it.
func (s *FileStore) open(ctx context.Context, att core.MediaAttachment, dl core.MediaDownloader) (*source, error) {
	if dl != nil {
		got, err := dl.DownloadMedia(ctx, att)
		if errors.Is(err, core.ErrMediaUseURL) {
			return s.open(ctx, att, nil)
		}
		if err != nil {
			return nil, err
		}
		if got == nil || got.Body == nil {
			return nil, fmt.Errorf("the platform returned no content")
		}
		return &source{Body: got.Body, MimeType: got.MimeType, Filename: got.Filename, Size: got.Size}, nil
	}

	downloadURL := att.URL
	switch {
	case strings.HasPrefix(downloadURL, "tgfile://"):
		resolved, err := s.resolveTelegramFileURL(ctx, downloadURL)
		if err != nil {
			return nil, fmt.Errorf("failed to resolve file URL: %w", scrubToken(err, s.telegramToken))
		}
		downloadURL = resolved
	case strings.HasPrefix(downloadURL, "http://"), strings.HasPrefix(downloadURL, "https://"):
	default:
		return nil, fmt.Errorf("this platform's files cannot be downloaded (no download link)")
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, downloadURL, nil)
	if err != nil {
		return nil, fmt.Errorf("failed to create request: %w", err)
	}
	resp, err := s.httpClient.Do(req)
	if err != nil {
		return nil, scrubToken(err, s.telegramToken)
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, fmt.Errorf("download failed with status: %d", resp.StatusCode)
	}
	return &source{
		Body:               resp.Body,
		MimeType:           resp.Header.Get("Content-Type"),
		ContentDisposition: resp.Header.Get("Content-Disposition"),
		Size:               resp.ContentLength,
	}, nil
}

// scrubToken keeps a bot token that is part of a download URL (Telegram's)
// out of an error a chat is shown.
func scrubToken(err error, token string) error {
	if token == "" || !strings.Contains(err.Error(), token) {
		return err
	}
	return errors.New(strings.ReplaceAll(err.Error(), token, "<token>"))
}

// baseMimeType is a MIME type without its parameters, lower-cased:
// "text/plain; charset=utf-8" is "text/plain".
func baseMimeType(t string) string {
	t, _, _ = strings.Cut(t, ";")
	return strings.ToLower(strings.TrimSpace(t))
}

func (s *FileStore) maxSize(mimeType string) int64 {
	if AllowedMIMETypes[mimeType] == "image" {
		return s.maxImageSize
	}
	return s.maxDocSize
}

func (s *FileStore) tooLarge(mimeType string, size int64) error {
	return fmt.Errorf("file too large: %d bytes (max %d bytes)", size, s.maxSize(mimeType))
}

// IsAllowedType checks if the mime type is allowed
func (s *FileStore) IsAllowedType(mimeType string) bool {
	_, ok := AllowedMIMETypes[mimeType]
	return ok
}

// IsAllowedSize checks if the size is within limits for the mime type
func (s *FileStore) IsAllowedSize(mimeType string, size int64) bool {
	fileType, ok := AllowedMIMETypes[mimeType]
	if !ok {
		return false
	}

	switch fileType {
	case "image":
		return size <= s.maxImageSize
	case "document":
		return size <= s.maxDocSize
	default:
		return false
	}
}

// GetDownloadDir returns the .download directory for a project
func (s *FileStore) GetDownloadDir(projectPath string) string {
	return filepath.Join(projectPath, ".agent")
}

// createExclusive creates dir/name, adding " (2)", " (3)" ... before the
// extension when the name is taken, so two files sent under one name (or two
// unnamed images in the same second) never overwrite each other.
func createExclusive(dir, name string) (*os.File, string, error) {
	ext := filepath.Ext(name)
	stem := strings.TrimSuffix(name, ext)
	for i := 1; i < 1000; i++ {
		candidate := name
		if i > 1 {
			candidate = fmt.Sprintf("%s (%d)%s", stem, i, ext)
		}
		f, err := os.OpenFile(filepath.Join(dir, candidate), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o666)
		if err == nil {
			return f, candidate, nil
		}
		if !os.IsExist(err) {
			return nil, "", err
		}
	}
	return nil, "", fmt.Errorf("too many files named %q", name)
}
