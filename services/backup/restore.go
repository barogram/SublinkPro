package backup

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"sublink/database"
)

// RestoreResult summarizes a validated offline restore.
type RestoreResult struct {
	AppVersion      string         `json:"appVersion"`
	DatabaseDialect string         `json:"databaseDialect"`
	DatabaseFile    string         `json:"databaseFile"`
	Files           []ManifestFile `json:"files"`
	BackupCreatedAt string         `json:"backupCreatedAt"`
	Warnings        []string       `json:"warnings,omitempty"`
}

type plannedArchiveEntry struct {
	archivePath string
	zipFile     *zip.File
	top         string
	rel         string
	isDir       bool
}

type stagedArchiveFile struct {
	rel  string
	path string
}

type restoreStage struct {
	root  string
	files []stagedArchiveFile
	dirs  []string
}

// RestoreArchive validates a backup ZIP and restores its db/ and template/
// files without initializing a database or starting application services.
func RestoreArchive(ctx context.Context, archivePath, dbDir, templateDir string, force bool) (RestoreResult, error) {
	result := RestoreResult{Files: []ManifestFile{}}
	if strings.TrimSpace(archivePath) == "" {
		return result, errors.New("备份文件路径不能为空")
	}
	if strings.TrimSpace(dbDir) == "" || strings.TrimSpace(templateDir) == "" {
		return result, errors.New("恢复目标目录不能为空")
	}
	info, err := os.Stat(archivePath)
	if err != nil {
		return result, fmt.Errorf("读取备份文件失败: %w", err)
	}
	if !info.Mode().IsRegular() {
		return result, errors.New("备份文件不是普通文件")
	}
	if info.Size() > MaxBackupArchiveBytes {
		return result, fmt.Errorf("备份文件超过 %d 字节限制", MaxBackupArchiveBytes)
	}
	reader, err := zip.OpenReader(archivePath)
	if err != nil {
		return result, fmt.Errorf("打开备份压缩包失败: %w", err)
	}
	defer func() { _ = reader.Close() }()
	if err := ValidateRestoreEntries(reader.File); err != nil {
		return result, err
	}

	hasManifest := false
	for _, file := range reader.File {
		cleaned, _, err := cleanArchiveEntryName(file.Name)
		if err == nil && cleaned == ManifestName {
			hasManifest = true
			break
		}
	}
	var manifest *Manifest
	if hasManifest {
		manifest, err = ValidateArchiveManifest(ctx, reader.File)
		if err != nil {
			return result, fmt.Errorf("备份校验失败: %w", err)
		}
	} else {
		result.Warnings = append(result.Warnings, "备份没有校验清单（旧版格式），仅执行条目安全校验")
	}

	absDBDir, err := filepath.Abs(dbDir)
	if err != nil {
		return result, fmt.Errorf("解析数据目录失败: %w", err)
	}
	absTemplateDir, err := filepath.Abs(templateDir)
	if err != nil {
		return result, fmt.Errorf("解析模板目录失败: %w", err)
	}
	if err := validateDistinctRestoreTargets(absDBDir, absTemplateDir); err != nil {
		return result, err
	}

	entries, err := planRestoreEntries(reader.File)
	if err != nil {
		return result, err
	}
	dbFiles := 0
	templateFiles := 0
	for _, entry := range entries {
		if entry.isDir {
			continue
		}
		if entry.top == "db" {
			dbFiles++
		} else {
			templateFiles++
		}
	}
	if dbFiles == 0 {
		return result, errors.New("备份中未找到数据库文件")
	}
	if err := checkRestoreTarget(absDBDir, force); err != nil {
		return result, err
	}
	if templateFiles > 0 {
		if err := checkRestoreTarget(absTemplateDir, force); err != nil {
			return result, err
		}
	}

	var dialect, databaseFile string
	var expected map[string]ManifestFile
	if manifest != nil {
		dialect = manifest.DatabaseDialect
		databaseFile = manifest.DatabaseFile
		expected = make(map[string]ManifestFile, len(manifest.Files))
		for _, item := range manifest.Files {
			expected[item.Path] = ManifestFile{Path: item.Path, Size: item.Size, SHA256: strings.ToLower(item.SHA256)}
		}
		result.AppVersion = manifest.AppVersion
		result.BackupCreatedAt = manifest.CreatedAt
	} else {
		dialect, databaseFile, err = detectLegacyDatabaseFile(entries)
		if err != nil {
			return result, err
		}
	}

	stages := make(map[string]*restoreStage)
	var stagingDirs []string
	defer func() {
		for _, dir := range stagingDirs {
			_ = os.RemoveAll(dir)
		}
	}()
	ensureStage := func(top string) (*restoreStage, error) {
		if stage := stages[top]; stage != nil {
			return stage, nil
		}
		target := absDBDir
		if top == "template" {
			target = absTemplateDir
		}
		parent := filepath.Dir(target)
		if err := os.MkdirAll(parent, 0o755); err != nil {
			return nil, fmt.Errorf("创建恢复临时目录失败: %w", err)
		}
		dir, err := os.MkdirTemp(parent, ".sublink-restore-"+top+"-*")
		if err != nil {
			return nil, fmt.Errorf("创建恢复临时目录失败: %w", err)
		}
		if err := os.Chmod(dir, 0o700); err != nil {
			_ = os.RemoveAll(dir)
			return nil, fmt.Errorf("设置恢复临时目录权限失败: %w", err)
		}
		stagingDirs = append(stagingDirs, dir)
		stage := &restoreStage{root: dir}
		stages[top] = stage
		return stage, nil
	}

	var extractedTotal int64
	legacyFiles := make([]ManifestFile, 0)
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return result, err
		}
		if entry.isDir && entry.rel == "" {
			continue
		}
		stage, err := ensureStage(entry.top)
		if err != nil {
			return result, err
		}
		if entry.isDir {
			if err := os.MkdirAll(filepath.Join(stage.root, filepath.FromSlash(entry.rel)), 0o700); err != nil {
				return result, fmt.Errorf("创建恢复暂存目录失败: %w", err)
			}
			stage.dirs = append(stage.dirs, entry.rel)
			continue
		}
		stagedPath := filepath.Join(stage.root, filepath.FromSlash(entry.rel))
		if err := os.MkdirAll(filepath.Dir(stagedPath), 0o700); err != nil {
			return result, fmt.Errorf("创建恢复暂存目录失败: %w", err)
		}
		size, digest, err := extractZipEntry(ctx, entry.zipFile, stagedPath, MaxRestoreFileBytes)
		if err != nil {
			return result, fmt.Errorf("解压备份文件 %s 失败: %w", entry.archivePath, err)
		}
		extractedTotal += size
		if extractedTotal > MaxRestoreExtractedBytes {
			return result, fmt.Errorf("备份解压后超过 %d 字节限制", MaxRestoreExtractedBytes)
		}
		if manifest != nil {
			item, ok := expected[entry.archivePath]
			if !ok {
				return result, fmt.Errorf("备份压缩包含清单外的文件: %s", entry.archivePath)
			}
			if size != item.Size {
				return result, fmt.Errorf("备份文件 %s 大小与校验清单不一致", entry.archivePath)
			}
			if digest != item.SHA256 {
				return result, fmt.Errorf("备份文件 %s 的 SHA-256 校验失败", entry.archivePath)
			}
		} else {
			legacyFiles = append(legacyFiles, ManifestFile{Path: entry.archivePath, Size: size, SHA256: digest})
		}
		stage.files = append(stage.files, stagedArchiveFile{rel: entry.rel, path: stagedPath})
	}

	dbStage := stages["db"]
	if dbStage == nil {
		return result, errors.New("备份中未找到数据库文件")
	}
	dbRel := strings.TrimPrefix(databaseFile, "db/")
	dbStagedPath := filepath.Join(dbStage.root, filepath.FromSlash(dbRel))
	if _, err := os.Lstat(dbStagedPath); err != nil {
		return result, fmt.Errorf("备份中未找到数据库文件 %s: %w", databaseFile, err)
	}
	if dialect == database.DialectSQLite {
		if err := database.CheckSQLiteIntegrity(ctx, dbStagedPath); err != nil {
			return result, fmt.Errorf("SQLite 备份校验失败: %w", err)
		}
	} else {
		if err := validateSQLDump(dbStagedPath); err != nil {
			return result, fmt.Errorf("%s 备份校验失败: %w", dialect, err)
		}
	}

	if err := replaceRestoreTarget(absDBDir, dbStage, force); err != nil {
		return result, err
	}
	if templateStage := stages["template"]; templateStage != nil {
		if err := replaceRestoreTarget(absTemplateDir, templateStage, force); err != nil {
			return result, err
		}
	}
	if dialect == database.DialectSQLite {
		targetDB := filepath.Join(absDBDir, filepath.FromSlash(dbRel))
		if err := removeSQLiteSidecars(targetDB); err != nil {
			return result, err
		}
	}

	result.DatabaseDialect = dialect
	result.DatabaseFile = databaseFile
	if manifest != nil {
		result.Files = append(result.Files, manifest.Files...)
	} else {
		result.Files = append(result.Files, legacyFiles...)
	}
	sort.Slice(result.Files, func(i, j int) bool { return result.Files[i].Path < result.Files[j].Path })
	return result, nil
}

func planRestoreEntries(files []*zip.File) ([]plannedArchiveEntry, error) {
	entries := make([]plannedArchiveEntry, 0, len(files))
	seenFiles := make(map[string]bool)
	for _, file := range files {
		cleaned, nameIsDir, err := cleanArchiveEntryName(file.Name)
		if err != nil {
			return nil, fmt.Errorf("备份压缩包含非法路径: %s", file.Name)
		}
		isDir := nameIsDir || file.FileInfo().IsDir()
		if cleaned == ManifestName {
			if isDir {
				return nil, errors.New("备份校验清单不能是目录")
			}
			continue
		}
		top, rel, ok := splitAllowedArchivePath(cleaned, isDir)
		if !ok {
			return nil, fmt.Errorf("备份压缩包含不支持的顶层路径: %s", file.Name)
		}
		if !isDir {
			if seenFiles[cleaned] {
				return nil, fmt.Errorf("备份压缩包含重复文件: %s", cleaned)
			}
			seenFiles[cleaned] = true
		}
		entries = append(entries, plannedArchiveEntry{archivePath: cleaned, zipFile: file, top: top, rel: rel, isDir: isDir})
	}
	return entries, nil
}

func detectLegacyDatabaseFile(entries []plannedArchiveEntry) (string, string, error) {
	dbFiles := make(map[string]*zip.File)
	for _, entry := range entries {
		if entry.isDir || entry.top != "db" {
			continue
		}
		dbFiles[entry.archivePath] = entry.zipFile
	}
	if marker, ok := dbFiles["db/"+DatabaseBackupMarker]; ok {
		if marker.UncompressedSize64 > 4096 {
			return "", "", errors.New("备份数据库标记无效")
		}
		reader, err := marker.Open()
		if err != nil {
			return "", "", fmt.Errorf("读取备份数据库标记失败: %w", err)
		}
		data, readErr := io.ReadAll(io.LimitReader(reader, 4097))
		closeErr := reader.Close()
		if err := errors.Join(readErr, closeErr); err != nil {
			return "", "", fmt.Errorf("读取备份数据库标记失败: %w", err)
		}
		if len(data) > 4096 {
			return "", "", errors.New("备份数据库标记无效")
		}
		name := string(data)
		if name == "" || name == "." || strings.Contains(name, "\\") || path.Clean(name) != name ||
			strings.HasPrefix(name, "../") || !filepath.IsLocal(filepath.FromSlash(name)) {
			return "", "", errors.New("备份数据库标记路径无效")
		}
		databaseFile := "db/" + name
		databaseZip, ok := dbFiles[databaseFile]
		if !ok {
			return "", "", errors.New("备份数据库标记指定的文件不存在")
		}
		dialect, err := legacyDialect(databaseFile, databaseZip)
		if err != nil {
			return "", "", err
		}
		return dialect, databaseFile, nil
	}

	names := make([]string, 0, len(dbFiles))
	for name := range dbFiles {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		ext := strings.ToLower(path.Ext(path.Base(name)))
		if ext == ".db" || ext == ".sqlite" || ext == ".sqlite3" {
			return database.DialectSQLite, name, nil
		}
	}
	for _, name := range names {
		if _, ok := ServerDumpDialect(path.Base(name)); ok {
			dialect, err := legacyDialect(name, dbFiles[name])
			if err != nil {
				return "", "", err
			}
			return dialect, name, nil
		}
	}
	return "", "", errors.New("备份中未找到数据库文件")
}

func legacyDialect(databaseFile string, file *zip.File) (string, error) {
	dialect, ok := ServerDumpDialect(path.Base(databaseFile))
	if !ok {
		return database.DialectSQLite, nil
	}
	if file != nil && file.UncompressedSize64 >= 16 {
		reader, err := file.Open()
		if err != nil {
			return "", fmt.Errorf("读取备份数据库文件失败: %w", err)
		}
		header := make([]byte, 16)
		_, readErr := io.ReadFull(reader, header)
		closeErr := reader.Close()
		if err := errors.Join(readErr, closeErr); err != nil && !errors.Is(err, io.ErrUnexpectedEOF) && !errors.Is(err, io.EOF) {
			return "", fmt.Errorf("读取备份数据库文件失败: %w", err)
		}
		if readErr == nil && string(header) == "SQLite format 3\x00" {
			return database.DialectSQLite, nil
		}
	}
	return dialect, nil
}

func extractZipEntry(ctx context.Context, file *zip.File, stagedPath string, limit int64) (int64, string, error) {
	source, err := file.Open()
	if err != nil {
		return 0, "", err
	}
	target, err := os.OpenFile(stagedPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		_ = source.Close()
		return 0, "", err
	}
	hasher := sha256.New()
	written, copyErr := io.Copy(io.MultiWriter(target, hasher), io.LimitReader(archiveContextReader{ctx: ctx, Reader: source}, limit+1))
	syncErr := target.Sync()
	targetCloseErr := target.Close()
	sourceCloseErr := source.Close()
	if copyErr != nil {
		return 0, "", copyErr
	}
	if written > limit {
		return 0, "", fmt.Errorf("文件超过 %d 字节限制", limit)
	}
	if err := errors.Join(syncErr, targetCloseErr, sourceCloseErr); err != nil {
		return 0, "", err
	}
	return written, hex.EncodeToString(hasher.Sum(nil)), nil
}

func validateDistinctRestoreTargets(dbDir, templateDir string) error {
	if dbDir == templateDir {
		return errors.New("数据目录与模板目录不能相同")
	}
	if rel, err := filepath.Rel(dbDir, templateDir); err == nil && filepath.IsLocal(rel) {
		return errors.New("模板目录不能位于数据目录内")
	}
	if rel, err := filepath.Rel(templateDir, dbDir); err == nil && filepath.IsLocal(rel) {
		return errors.New("数据目录不能位于模板目录内")
	}
	return nil
}

func checkRestoreTarget(target string, force bool) error {
	info, err := os.Lstat(target)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("检查恢复目标目录失败: %w", err)
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("恢复目标目录不能是符号链接: %s", target)
	}
	if !info.IsDir() {
		return fmt.Errorf("恢复目标路径不是目录: %s", target)
	}
	if force {
		return nil
	}
	entries, err := os.ReadDir(target)
	if err != nil {
		return fmt.Errorf("读取恢复目标目录失败: %w", err)
	}
	if len(entries) > 0 {
		return fmt.Errorf("恢复目标目录非空，请使用 --force 替换归档内文件: %s", target)
	}
	return nil
}

func replaceRestoreTarget(target string, stage *restoreStage, force bool) error {
	if stage == nil {
		return nil
	}
	if err := checkRestoreTarget(target, force); err != nil {
		return err
	}
	if err := os.MkdirAll(target, 0o755); err != nil {
		return fmt.Errorf("创建恢复目标目录失败: %w", err)
	}
	info, err := os.Lstat(target)
	if err != nil {
		return fmt.Errorf("检查恢复目标目录失败: %w", err)
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		return fmt.Errorf("恢复目标目录无效: %s", target)
	}
	sort.Slice(stage.dirs, func(i, j int) bool {
		leftDepth := strings.Count(stage.dirs[i], "/")
		rightDepth := strings.Count(stage.dirs[j], "/")
		if leftDepth == rightDepth {
			return stage.dirs[i] < stage.dirs[j]
		}
		return leftDepth < rightDepth
	})
	for _, dir := range stage.dirs {
		if err := ensureTargetSubdirectory(target, dir); err != nil {
			return err
		}
	}
	for _, file := range stage.files {
		if parent := path.Dir(file.rel); parent != "." {
			if err := ensureTargetSubdirectory(target, parent); err != nil {
				return err
			}
		}
		targetPath := filepath.Join(target, filepath.FromSlash(file.rel))
		if existing, err := os.Lstat(targetPath); err == nil {
			if existing.Mode()&os.ModeSymlink != 0 {
				return fmt.Errorf("恢复目标包含符号链接，拒绝替换: %s", targetPath)
			}
			if existing.IsDir() {
				return fmt.Errorf("恢复目标路径是目录，无法替换文件: %s", targetPath)
			}
			if !existing.Mode().IsRegular() {
				return fmt.Errorf("恢复目标不是普通文件: %s", targetPath)
			}
		} else if !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("检查恢复目标文件失败: %w", err)
		}
		if err := os.Rename(file.path, targetPath); err != nil {
			return fmt.Errorf("替换恢复文件失败 %s: %w", targetPath, err)
		}
	}
	return nil
}

func ensureTargetSubdirectory(target, rel string) error {
	if rel == "" || rel == "." {
		return nil
	}
	current := target
	for _, segment := range strings.Split(rel, "/") {
		if segment == "" || segment == "." || segment == ".." {
			return fmt.Errorf("恢复目标包含非法路径: %s", rel)
		}
		current = filepath.Join(current, segment)
		info, err := os.Lstat(current)
		if errors.Is(err, os.ErrNotExist) {
			if err := os.Mkdir(current, 0o755); err != nil {
				return fmt.Errorf("创建恢复目标目录失败: %w", err)
			}
			continue
		}
		if err != nil {
			return fmt.Errorf("检查恢复目标目录失败: %w", err)
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("恢复目标包含符号链接，拒绝写入: %s", current)
		}
		if !info.IsDir() {
			return fmt.Errorf("恢复目标路径不是目录: %s", current)
		}
	}
	return nil
}

func removeSQLiteSidecars(dbPath string) error {
	for _, suffix := range []string{"-wal", "-shm", "-journal"} {
		sidecar := dbPath + suffix
		info, err := os.Lstat(sidecar)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return fmt.Errorf("检查旧 SQLite 附属文件失败: %w", err)
		}
		if info.IsDir() {
			return fmt.Errorf("SQLite 附属路径是目录，无法清理: %s", sidecar)
		}
		if err := os.Remove(sidecar); err != nil {
			return fmt.Errorf("清理旧 SQLite 附属文件失败: %w", err)
		}
	}
	return nil
}

func validateSQLDump(dumpPath string) error {
	info, err := os.Stat(dumpPath)
	if err != nil {
		return err
	}
	if info.Size() == 0 {
		return errors.New("SQL 导出文件为空")
	}
	file, err := os.Open(dumpPath)
	if err != nil {
		return err
	}
	defer func() { _ = file.Close() }()

	const keep = 64
	buffer := make([]byte, 64*1024)
	carry := ""
	hasSQL := false
	for {
		n, readErr := file.Read(buffer)
		if n > 0 {
			chunk := strings.ToLower(carry + string(buffer[:n]))
			if strings.Contains(chunk, "create table") || strings.Contains(chunk, "insert into") || strings.Contains(chunk, "sublinkpro data backup") {
				hasSQL = true
				break
			}
			if len(chunk) > keep {
				carry = chunk[len(chunk)-keep:]
			} else {
				carry = chunk
			}
		}
		if errors.Is(readErr, io.EOF) {
			break
		}
		if readErr != nil {
			return fmt.Errorf("读取 SQL 导出文件失败: %w", readErr)
		}
	}
	if !hasSQL {
		return errors.New("SQL 导出文件不包含有效 SQL")
	}
	return nil
}
