package backup

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"sublink/database"
)

const (
	// ManifestName is the root entry that records file sizes and SHA-256 digests.
	ManifestName          = "backup-manifest.json"
	ManifestFormatVersion = 1
	maxManifestBytes      = int64(16 << 20)
)

// ManifestFile describes one archived file.
type ManifestFile struct {
	Path   string `json:"path"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

// Manifest is written to the root of every new backup archive.
type Manifest struct {
	FormatVersion   int            `json:"formatVersion"`
	AppVersion      string         `json:"appVersion"`
	CreatedAt       string         `json:"createdAt"`
	DatabaseDialect string         `json:"databaseDialect"`
	DatabaseFile    string         `json:"databaseFile"`
	FileCount       int            `json:"fileCount"`
	Files           []ManifestFile `json:"files"`
}

func cleanArchiveEntryName(name string) (string, bool, error) {
	isDir := strings.HasSuffix(name, "/")
	trimmed := strings.TrimSuffix(name, "/")
	if trimmed == "" || strings.HasPrefix(name, "/") || strings.Contains(name, "\\") || strings.ContainsRune(name, 0) {
		return "", isDir, fmt.Errorf("非法路径")
	}
	cleaned := path.Clean(trimmed)
	if cleaned != trimmed || cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, "../") || !filepath.IsLocal(filepath.FromSlash(cleaned)) {
		return "", isDir, fmt.Errorf("非法路径")
	}
	return cleaned, isDir, nil
}

func splitAllowedArchivePath(cleaned string, isDir bool) (string, string, bool) {
	if cleaned == "db" || cleaned == "template" {
		if !isDir {
			return "", "", false
		}
		return cleaned, "", true
	}
	top, rel, found := strings.Cut(cleaned, "/")
	if !found || (top != "db" && top != "template") || rel == "" {
		return "", "", false
	}
	return top, rel, true
}

func hashZipEntry(ctx context.Context, file *zip.File, limit int64) (int64, string, error) {
	reader, err := file.Open()
	if err != nil {
		return 0, "", err
	}
	hasher := sha256.New()
	written, copyErr := io.Copy(hasher, io.LimitReader(archiveContextReader{ctx: ctx, Reader: reader}, limit+1))
	closeErr := reader.Close()
	if err := errors.Join(copyErr, closeErr); err != nil {
		return 0, "", err
	}
	if written > limit {
		return 0, "", fmt.Errorf("文件超过 %d 字节限制", limit)
	}
	return written, hex.EncodeToString(hasher.Sum(nil)), nil
}

// ValidateArchiveManifest validates archive entry safety, the manifest fields,
// every file's size and SHA-256, and rejects files absent from the manifest.
func ValidateArchiveManifest(ctx context.Context, files []*zip.File) (*Manifest, error) {
	if err := ValidateRestoreEntries(files); err != nil {
		return nil, err
	}

	actual := make(map[string]*zip.File)
	var manifestFile *zip.File
	for _, file := range files {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		cleaned, nameIsDir, err := cleanArchiveEntryName(file.Name)
		if err != nil {
			return nil, fmt.Errorf("备份压缩包含非法路径: %s", file.Name)
		}
		isDir := nameIsDir || file.FileInfo().IsDir()
		if isDir {
			if cleaned == ManifestName {
				return nil, errors.New("备份校验清单不能是目录")
			}
			if _, _, ok := splitAllowedArchivePath(cleaned, true); !ok {
				return nil, fmt.Errorf("备份压缩包含不支持的顶层路径: %s", file.Name)
			}
			continue
		}
		if cleaned == ManifestName {
			if manifestFile != nil {
				return nil, errors.New("备份压缩包含重复的校验清单")
			}
			manifestFile = file
			continue
		}
		if _, _, ok := splitAllowedArchivePath(cleaned, false); !ok {
			return nil, fmt.Errorf("备份压缩包含不支持的顶层路径: %s", file.Name)
		}
		if _, exists := actual[cleaned]; exists {
			return nil, fmt.Errorf("备份压缩包含重复文件: %s", cleaned)
		}
		actual[cleaned] = file
	}
	if manifestFile == nil {
		return nil, fmt.Errorf("备份压缩缺少校验清单 %s", ManifestName)
	}
	if manifestFile.UncompressedSize64 > uint64(maxManifestBytes) {
		return nil, fmt.Errorf("备份校验清单超过 %d 字节限制", maxManifestBytes)
	}
	reader, err := manifestFile.Open()
	if err != nil {
		return nil, fmt.Errorf("读取备份校验清单失败: %w", err)
	}
	data, readErr := io.ReadAll(io.LimitReader(archiveContextReader{ctx: ctx, Reader: reader}, maxManifestBytes+1))
	closeErr := reader.Close()
	if err := errors.Join(readErr, closeErr); err != nil {
		return nil, fmt.Errorf("读取备份校验清单失败: %w", err)
	}
	if int64(len(data)) > maxManifestBytes {
		return nil, fmt.Errorf("备份校验清单超过 %d 字节限制", maxManifestBytes)
	}

	var manifest Manifest
	if err := json.Unmarshal(data, &manifest); err != nil {
		return nil, fmt.Errorf("解析备份校验清单失败: %w", err)
	}
	if manifest.FormatVersion != ManifestFormatVersion {
		return nil, fmt.Errorf("不支持的备份校验清单格式版本: %d", manifest.FormatVersion)
	}
	if strings.TrimSpace(manifest.AppVersion) == "" {
		return nil, errors.New("备份校验清单缺少 appVersion")
	}
	if _, err := time.Parse(time.RFC3339, manifest.CreatedAt); err != nil {
		return nil, fmt.Errorf("备份校验清单 createdAt 无效: %w", err)
	}
	switch manifest.DatabaseDialect {
	case database.DialectSQLite, database.DialectMySQL, database.DialectPostgres:
	default:
		return nil, fmt.Errorf("备份校验清单数据库类型无效: %q", manifest.DatabaseDialect)
	}
	dbPath, dbIsDir, err := cleanArchiveEntryName(manifest.DatabaseFile)
	if err != nil || dbIsDir || dbPath != manifest.DatabaseFile || !strings.HasPrefix(dbPath, "db/") || dbPath == "db/"+DatabaseBackupMarker {
		return nil, fmt.Errorf("备份校验清单 databaseFile 无效: %q", manifest.DatabaseFile)
	}
	if manifest.DatabaseDialect != database.DialectSQLite {
		if dialect, ok := ServerDumpDialect(path.Base(dbPath)); !ok || dialect != manifest.DatabaseDialect {
			return nil, fmt.Errorf("备份校验清单数据库类型与导出文件不一致: %s", manifest.DatabaseFile)
		}
	}
	if manifest.FileCount != len(manifest.Files) {
		return nil, fmt.Errorf("备份校验清单 fileCount=%d 与文件列表数量 %d 不一致", manifest.FileCount, len(manifest.Files))
	}

	expected := make(map[string]ManifestFile, len(manifest.Files))
	for _, item := range manifest.Files {
		cleaned, isDir, err := cleanArchiveEntryName(item.Path)
		if err != nil || isDir || cleaned != item.Path {
			return nil, fmt.Errorf("备份校验清单包含无效文件路径: %q", item.Path)
		}
		if cleaned == ManifestName {
			return nil, errors.New("备份校验清单不能列出自身")
		}
		if _, _, ok := splitAllowedArchivePath(cleaned, false); !ok {
			return nil, fmt.Errorf("备份校验清单包含不支持的路径: %s", cleaned)
		}
		if _, exists := expected[cleaned]; exists {
			return nil, fmt.Errorf("备份校验清单包含重复文件: %s", cleaned)
		}
		if item.Size < 0 || item.Size > MaxRestoreFileBytes {
			return nil, fmt.Errorf("备份校验清单文件大小无效: %s", cleaned)
		}
		if len(item.SHA256) != 64 {
			return nil, fmt.Errorf("备份校验清单 SHA-256 无效: %s", cleaned)
		}
		decoded, err := hex.DecodeString(item.SHA256)
		if err != nil || len(decoded) != sha256.Size {
			return nil, fmt.Errorf("备份校验清单 SHA-256 无效: %s", cleaned)
		}
		expected[cleaned] = ManifestFile{Path: cleaned, Size: item.Size, SHA256: strings.ToLower(item.SHA256)}
	}
	if _, ok := expected[dbPath]; !ok {
		return nil, fmt.Errorf("备份校验清单缺少数据库文件: %s", dbPath)
	}

	extra := make([]string, 0)
	for name := range actual {
		if _, ok := expected[name]; !ok {
			extra = append(extra, name)
		}
	}
	if len(extra) > 0 {
		sort.Strings(extra)
		return nil, fmt.Errorf("备份压缩包含清单外的文件: %s", extra[0])
	}
	missing := make([]string, 0)
	for name := range expected {
		if _, ok := actual[name]; !ok {
			missing = append(missing, name)
		}
	}
	if len(missing) > 0 {
		sort.Strings(missing)
		return nil, fmt.Errorf("备份压缩缺少清单中的文件: %s", missing[0])
	}

	names := make([]string, 0, len(actual))
	for name := range actual {
		names = append(names, name)
	}
	sort.Strings(names)
	var total int64
	for _, name := range names {
		file := actual[name]
		item := expected[name]
		size, digest, err := hashZipEntry(ctx, file, MaxRestoreFileBytes)
		if err != nil {
			return nil, fmt.Errorf("校验备份文件 %s 失败: %w", name, err)
		}
		total += size
		if total > MaxRestoreExtractedBytes {
			return nil, fmt.Errorf("备份解压后超过 %d 字节限制", MaxRestoreExtractedBytes)
		}
		if size != int64(file.UncompressedSize64) || size != item.Size {
			return nil, fmt.Errorf("备份文件 %s 大小与校验清单不一致", name)
		}
		if digest != item.SHA256 {
			return nil, fmt.Errorf("备份文件 %s 的 SHA-256 校验失败", name)
		}
	}
	return &manifest, nil
}
