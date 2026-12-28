package backup

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"sublink/database"
	"sublink/internal/buildinfo"
	"sublink/internal/testutil"
)

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func testSQLiteBytes(t *testing.T, value string) []byte {
	t.Helper()
	path := filepath.Join(t.TempDir(), "snapshot.db")
	db, err := gorm.Open(sqlite.Open(path), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("CREATE TABLE items (id INTEGER PRIMARY KEY, value TEXT)").Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("INSERT INTO items VALUES (1, ?)", value).Error; err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	if err := sqlDB.Close(); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func testManifestFor(entries map[string][]byte, dialect, databaseFile string) Manifest {
	names := make([]string, 0, len(entries))
	for name := range entries {
		names = append(names, name)
	}
	sort.Strings(names)
	files := make([]ManifestFile, 0, len(names))
	for _, name := range names {
		files = append(files, ManifestFile{Path: name, Size: int64(len(entries[name])), SHA256: sha256Hex(entries[name])})
	}
	return Manifest{
		FormatVersion:   ManifestFormatVersion,
		AppVersion:      "test-app",
		CreatedAt:       "2026-12-28T01:02:03Z",
		DatabaseDialect: dialect,
		DatabaseFile:    databaseFile,
		FileCount:       len(files),
		Files:           files,
	}
}

func copyTestEntries(entries map[string][]byte) map[string][]byte {
	copied := make(map[string][]byte, len(entries))
	for name, data := range entries {
		copied[name] = append([]byte(nil), data...)
	}
	return copied
}

func writeTestZip(t *testing.T, entries map[string][]byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "backup.zip")
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	writer := zip.NewWriter(file)
	names := make([]string, 0, len(entries))
	for name := range entries {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		entry, err := writer.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := entry.Write(entries[name]); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	return path
}

func writeTestArchiveWithManifest(t *testing.T, entries map[string][]byte, manifest Manifest) string {
	t.Helper()
	content := copyTestEntries(entries)
	data, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	content[ManifestName] = data
	return writeTestZip(t, content)
}

func validBackupEntries(t *testing.T) map[string][]byte {
	t.Helper()
	return map[string][]byte{
		"db/" + DatabaseBackupMarker: []byte("sublink.db"),
		"db/sublink.db":              testSQLiteBytes(t, "from-backup"),
		"template/custom.yaml":       []byte("rules"),
	}
}

func TestCreateArchiveFileWritesValidManifest(t *testing.T) {
	oldVersion := buildinfo.Version
	buildinfo.Version = "test-version-1"
	t.Cleanup(func() { buildinfo.Version = oldVersion })

	oldDB, oldDialect := database.DB, database.Dialect
	root := t.TempDir()
	dbDir := filepath.Join(root, "db")
	t.Chdir(root)
	t.Setenv("SUBLINK_DB_PATH", dbDir)
	if err := os.MkdirAll(dbDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir("template", 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join("template", "custom.yaml"), []byte("rules"), 0o600); err != nil {
		t.Fatal(err)
	}
	sourcePath := filepath.Join(dbDir, "sublink.db")
	db, err := gorm.Open(sqlite.Open(sourcePath), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(1)
	database.DB, database.Dialect = db, database.DialectSQLite
	t.Cleanup(func() {
		database.DB, database.Dialect = oldDB, oldDialect
		testutil.CloseDB(t, db)
	})
	if err := db.Exec("CREATE TABLE items (id INTEGER PRIMARY KEY, value TEXT)").Error; err != nil {
		t.Fatal(err)
	}

	archive, err := CreateArchiveFile(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Remove(archive.Path) })

	reader, err := zip.OpenReader(archive.Path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = reader.Close() }()
	contents := map[string][]byte{}
	var manifestData []byte
	for _, file := range reader.File {
		if file.FileInfo().IsDir() {
			continue
		}
		entry, err := file.Open()
		if err != nil {
			t.Fatal(err)
		}
		data, readErr := io.ReadAll(entry)
		closeErr := entry.Close()
		if readErr != nil || closeErr != nil {
			t.Fatalf("read %s: %v, %v", file.Name, readErr, closeErr)
		}
		if file.Name == ManifestName {
			manifestData = data
			continue
		}
		contents[file.Name] = data
	}
	if len(manifestData) == 0 {
		t.Fatal("backup manifest is missing")
	}
	var manifest Manifest
	if err := json.Unmarshal(manifestData, &manifest); err != nil {
		t.Fatal(err)
	}
	if manifest.FormatVersion != ManifestFormatVersion || manifest.AppVersion != "test-version-1" ||
		manifest.DatabaseDialect != database.DialectSQLite || manifest.DatabaseFile != "db/sublink.db" {
		t.Fatalf("unexpected manifest fields: %+v", manifest)
	}
	if _, err := time.Parse(time.RFC3339, manifest.CreatedAt); err != nil {
		t.Fatalf("invalid createdAt: %v", err)
	}
	if manifest.FileCount != len(contents) || manifest.FileCount != len(manifest.Files) {
		t.Fatalf("fileCount=%d manifest files=%d actual files=%d", manifest.FileCount, len(manifest.Files), len(contents))
	}
	for i, item := range manifest.Files {
		if i > 0 && manifest.Files[i-1].Path >= item.Path {
			t.Fatalf("manifest files are not sorted: %+v", manifest.Files)
		}
		if strings.HasSuffix(item.Path, "/") {
			t.Fatalf("directory listed in manifest: %s", item.Path)
		}
		want := contents[item.Path]
		if item.Size != int64(len(want)) || item.SHA256 != sha256Hex(want) {
			t.Fatalf("manifest entry does not match content: %+v", item)
		}
	}
	if string(contents["db/sublink.db"]) == "" || string(contents["template/custom.yaml"]) != "rules" {
		t.Fatal("backup archive lost expected files")
	}

	validated, err := ValidateArchiveManifest(context.Background(), reader.File)
	if err != nil {
		t.Fatal(err)
	}
	if validated.FileCount != manifest.FileCount {
		t.Fatalf("validated fileCount=%d", validated.FileCount)
	}
}

func TestWriteArchiveManifestForServerDialect(t *testing.T) {
	for _, dialect := range []string{database.DialectMySQL, database.DialectPostgres} {
		t.Run(dialect, func(t *testing.T) {
			root := t.TempDir()
			content := "-- SublinkPro data backup v1 " + dialect + "\nCREATE TABLE sample (id int);\n"
			if dialect == database.DialectPostgres {
				content = "-- SublinkPro data backup v1 postgres\nCREATE TABLE sample (id int);\n"
			}
			sqlPath := filepath.Join(root, "export.sql")
			if err := os.WriteFile(sqlPath, []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
			templateDir := filepath.Join(root, "template")
			if err := os.Mkdir(templateDir, 0o700); err != nil {
				t.Fatal(err)
			}
			relative := "mysql.sql"
			if dialect == database.DialectPostgres {
				relative = "postgresql.sql"
			}
			var buffer bytes.Buffer
			if err := writeArchive(context.Background(), &buffer, []archiveFolder{{templateDir, "template"}}, &archiveSnapshot{
				path: sqlPath, relative: relative, sqliteRelative: "sublink.db", dialect: dialect,
			}); err != nil {
				t.Fatal(err)
			}
			reader, err := zip.NewReader(bytes.NewReader(buffer.Bytes()), int64(buffer.Len()))
			if err != nil {
				t.Fatal(err)
			}
			manifest, err := ValidateArchiveManifest(context.Background(), reader.File)
			if err != nil {
				t.Fatal(err)
			}
			if manifest.DatabaseDialect != dialect || manifest.DatabaseFile != "db/"+relative {
				t.Fatalf("unexpected manifest: %+v", manifest)
			}
		})
	}
}

func TestValidateArchiveManifestRejectsInvalidArchives(t *testing.T) {
	baseEntries := validBackupEntries(t)
	baseManifest := testManifestFor(baseEntries, database.DialectSQLite, "db/sublink.db")
	baseZip := writeTestArchiveWithManifest(t, baseEntries, baseManifest)

	readZip := func(t *testing.T, path string) *zip.ReadCloser {
		t.Helper()
		reader, err := zip.OpenReader(path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = reader.Close() })
		return reader
	}
	if _, err := ValidateArchiveManifest(context.Background(), readZip(t, baseZip).File); err != nil {
		t.Fatalf("valid archive rejected: %v", err)
	}

	cases := []struct {
		name    string
		build   func(t *testing.T) string
		wantErr string
	}{
		{
			name: "missing manifest",
			build: func(t *testing.T) string {
				return writeTestZip(t, copyTestEntries(baseEntries))
			},
			wantErr: "缺少校验清单",
		},
		{
			name: "tampered content",
			build: func(t *testing.T) string {
				entries := copyTestEntries(baseEntries)
				entries["template/custom.yaml"] = []byte("ruled")
				return writeTestArchiveWithManifest(t, entries, baseManifest)
			},
			wantErr: "SHA-256",
		},
		{
			name: "size mismatch",
			build: func(t *testing.T) string {
				entries := copyTestEntries(baseEntries)
				entries["template/custom.yaml"] = []byte("longer-template")
				return writeTestArchiveWithManifest(t, entries, baseManifest)
			},
			wantErr: "大小",
		},
		{
			name: "extra archive file",
			build: func(t *testing.T) string {
				entries := copyTestEntries(baseEntries)
				entries["db/extra.txt"] = []byte("extra")
				return writeTestArchiveWithManifest(t, entries, baseManifest)
			},
			wantErr: "清单外的文件",
		},
		{
			name: "missing manifest file",
			build: func(t *testing.T) string {
				manifest := baseManifest
				manifest.Files = append(append([]ManifestFile(nil), manifest.Files...), ManifestFile{
					Path: "db/missing.txt", Size: 1, SHA256: sha256Hex([]byte("x")),
				})
				manifest.FileCount = len(manifest.Files)
				return writeTestArchiveWithManifest(t, baseEntries, manifest)
			},
			wantErr: "缺少清单中的文件",
		},
		{
			name: "invalid format version",
			build: func(t *testing.T) string {
				manifest := baseManifest
				manifest.FormatVersion = 2
				return writeTestArchiveWithManifest(t, baseEntries, manifest)
			},
			wantErr: "格式版本",
		},
		{
			name: "invalid dialect",
			build: func(t *testing.T) string {
				manifest := baseManifest
				manifest.DatabaseDialect = "oracle"
				return writeTestArchiveWithManifest(t, baseEntries, manifest)
			},
			wantErr: "数据库类型",
		},
		{
			name: "invalid createdAt",
			build: func(t *testing.T) string {
				manifest := baseManifest
				manifest.CreatedAt = "yesterday"
				return writeTestArchiveWithManifest(t, baseEntries, manifest)
			},
			wantErr: "createdAt",
		},
		{
			name: "missing appVersion",
			build: func(t *testing.T) string {
				manifest := baseManifest
				manifest.AppVersion = ""
				return writeTestArchiveWithManifest(t, baseEntries, manifest)
			},
			wantErr: "appVersion",
		},
		{
			name: "database dialect file mismatch",
			build: func(t *testing.T) string {
				entries := copyTestEntries(baseEntries)
				entries["db/mysql.sql"] = []byte("CREATE TABLE t (id int);")
				entries["db/"+DatabaseBackupMarker] = []byte("mysql.sql")
				manifest := testManifestFor(entries, database.DialectPostgres, "db/mysql.sql")
				return writeTestArchiveWithManifest(t, entries, manifest)
			},
			wantErr: "不一致",
		},
		{
			name: "unsupported top-level path",
			build: func(t *testing.T) string {
				entries := copyTestEntries(baseEntries)
				entries["other/extra.txt"] = []byte("extra")
				manifest := testManifestFor(entries, database.DialectSQLite, "db/sublink.db")
				return writeTestArchiveWithManifest(t, entries, manifest)
			},
			wantErr: "不支持的顶层路径",
		},
		{
			name: "path traversal",
			build: func(t *testing.T) string {
				entries := copyTestEntries(baseEntries)
				entries["../escape.txt"] = []byte("escape")
				manifest := testManifestFor(baseEntries, database.DialectSQLite, "db/sublink.db")
				return writeTestArchiveWithManifest(t, entries, manifest)
			},
			wantErr: "非法路径",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			reader := readZip(t, tc.build(t))
			if _, err := ValidateArchiveManifest(context.Background(), reader.File); err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("expected error containing %q, got %v", tc.wantErr, err)
			}
		})
	}
}

func TestRestoreArchiveRestoresFiles(t *testing.T) {
	entries := validBackupEntries(t)
	manifest := testManifestFor(entries, database.DialectSQLite, "db/sublink.db")
	archivePath := writeTestArchiveWithManifest(t, entries, manifest)

	root := t.TempDir()
	outDir := filepath.Join(root, "restored")
	dbDir := filepath.Join(outDir, "db")
	templateDir := filepath.Join(outDir, "template")
	result, err := RestoreArchive(context.Background(), archivePath, dbDir, templateDir, false)
	if err != nil {
		t.Fatal(err)
	}
	if result.AppVersion != manifest.AppVersion || result.DatabaseDialect != database.DialectSQLite ||
		result.DatabaseFile != "db/sublink.db" || result.BackupCreatedAt != manifest.CreatedAt {
		t.Fatalf("unexpected result: %+v", result)
	}
	if len(result.Files) != len(entries) {
		t.Fatalf("result files=%d, want %d", len(result.Files), len(entries))
	}
	for i := 1; i < len(result.Files); i++ {
		if result.Files[i-1].Path >= result.Files[i].Path {
			t.Fatalf("result files not sorted: %+v", result.Files)
		}
	}
	if !bytes.Equal(readFile(t, filepath.Join(dbDir, "sublink.db")), entries["db/sublink.db"]) {
		t.Fatal("database snapshot was not restored")
	}
	if got := string(readFile(t, filepath.Join(dbDir, DatabaseBackupMarker))); got != "sublink.db" {
		t.Fatalf("marker = %q", got)
	}
	if got := string(readFile(t, filepath.Join(templateDir, "custom.yaml"))); got != "rules" {
		t.Fatalf("template = %q", got)
	}
	if err := database.CheckSQLiteIntegrity(context.Background(), filepath.Join(dbDir, "sublink.db")); err != nil {
		t.Fatal(err)
	}
	entriesOut, err := os.ReadDir(outDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entriesOut) != 2 || entriesOut[0].Name() != "db" || entriesOut[1].Name() != "template" {
		t.Fatalf("staging directories left behind: %#v", entriesOut)
	}
}

func readFile(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestRestoreArchiveForceReplacesArchiveFilesOnly(t *testing.T) {
	entries := validBackupEntries(t)
	manifest := testManifestFor(entries, database.DialectSQLite, "db/sublink.db")
	archivePath := writeTestArchiveWithManifest(t, entries, manifest)

	root := t.TempDir()
	dbDir := filepath.Join(root, "db")
	templateDir := filepath.Join(root, "template")
	for _, dir := range []string{dbDir, templateDir} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for name, content := range map[string]string{
		filepath.Join(dbDir, "sublink.db"):         "old-database",
		filepath.Join(dbDir, "sublink.db-wal"):     "stale-wal",
		filepath.Join(dbDir, "GeoLite2-City.mmdb"): "geoip",
		filepath.Join(dbDir, "notes.txt"):          "keep",
		filepath.Join(templateDir, "custom.yaml"):  "old-template",
		filepath.Join(templateDir, "old.yaml"):     "keep-old",
	} {
		if err := os.WriteFile(name, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	if _, err := RestoreArchive(context.Background(), archivePath, dbDir, templateDir, false); err == nil || !strings.Contains(err.Error(), "--force") {
		t.Fatalf("expected non-empty target rejection, got %v", err)
	}
	if got := string(readFile(t, filepath.Join(dbDir, "sublink.db"))); got != "old-database" {
		t.Fatalf("non-empty target was modified: %q", got)
	}

	if _, err := RestoreArchive(context.Background(), archivePath, dbDir, templateDir, true); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(readFile(t, filepath.Join(dbDir, "sublink.db")), entries["db/sublink.db"]) {
		t.Fatal("database snapshot was not replaced")
	}
	if _, err := os.Stat(filepath.Join(dbDir, "sublink.db-wal")); !os.IsNotExist(err) {
		t.Fatalf("stale WAL was not removed: %v", err)
	}
	if got := string(readFile(t, filepath.Join(dbDir, "GeoLite2-City.mmdb"))); got != "geoip" {
		t.Fatalf("unrelated data file changed: %q", got)
	}
	if got := string(readFile(t, filepath.Join(dbDir, "notes.txt"))); got != "keep" {
		t.Fatalf("unrelated data file removed: %q", got)
	}
	if got := string(readFile(t, filepath.Join(templateDir, "custom.yaml"))); got != "rules" {
		t.Fatalf("template was not replaced: %q", got)
	}
	if got := string(readFile(t, filepath.Join(templateDir, "old.yaml"))); got != "keep-old" {
		t.Fatalf("unrelated template file removed: %q", got)
	}
}

func TestRestoreArchiveRejectsSymlinkTarget(t *testing.T) {
	entries := validBackupEntries(t)
	manifest := testManifestFor(entries, database.DialectSQLite, "db/sublink.db")
	archivePath := writeTestArchiveWithManifest(t, entries, manifest)

	root := t.TempDir()
	realDir := filepath.Join(root, "real-db")
	if err := os.Mkdir(realDir, 0o700); err != nil {
		t.Fatal(err)
	}
	linkDir := filepath.Join(root, "db")
	if err := os.Symlink(realDir, linkDir); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if _, err := RestoreArchive(context.Background(), archivePath, linkDir, filepath.Join(root, "template"), true); err == nil || !strings.Contains(err.Error(), "符号链接") {
		t.Fatalf("expected symlink target rejection, got %v", err)
	}
	if info, err := os.Lstat(linkDir); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Fatal("symlink target was modified")
	}
}

func TestRestoreArchiveAcceptsLegacyArchiveWithWarning(t *testing.T) {
	for _, marker := range []bool{true, false} {
		name := "with-marker"
		if !marker {
			name = "without-marker"
		}
		t.Run(name, func(t *testing.T) {
			entries := map[string][]byte{
				"db/sublink.db":        testSQLiteBytes(t, "legacy"),
				"template/custom.yaml": []byte("rules"),
			}
			if marker {
				entries["db/"+DatabaseBackupMarker] = []byte("sublink.db")
			}
			archivePath := writeTestZip(t, entries)
			target := t.TempDir()
			dbDir := filepath.Join(target, "db")
			templateDir := filepath.Join(target, "template")
			result, err := RestoreArchive(context.Background(), archivePath, dbDir, templateDir, false)
			if err != nil {
				t.Fatal(err)
			}
			if len(result.Warnings) != 1 || !strings.Contains(result.Warnings[0], "校验清单") {
				t.Fatalf("expected legacy warning, got %#v", result.Warnings)
			}
			if result.DatabaseDialect != database.DialectSQLite || result.DatabaseFile != "db/sublink.db" {
				t.Fatalf("unexpected database info: %+v", result)
			}
			if result.AppVersion != "" || result.BackupCreatedAt != "" {
				t.Fatalf("legacy archive should not invent manifest fields: %+v", result)
			}
			if len(result.Files) != len(entries) {
				t.Fatalf("files=%d, want %d", len(result.Files), len(entries))
			}
			for _, item := range result.Files {
				if item.Size != int64(len(entries[item.Path])) || item.SHA256 != sha256Hex(entries[item.Path]) {
					t.Fatalf("unexpected file summary: %+v", item)
				}
			}
			if !bytes.Equal(readFile(t, filepath.Join(dbDir, "sublink.db")), entries["db/sublink.db"]) {
				t.Fatal("legacy database snapshot was not restored")
			}
			if got := string(readFile(t, filepath.Join(templateDir, "custom.yaml"))); got != "rules" {
				t.Fatalf("legacy template = %q", got)
			}
		})
	}
}

func TestRestoreArchiveLegacySQLiteNamedLikeServerDump(t *testing.T) {
	entries := map[string][]byte{
		"db/" + DatabaseBackupMarker: []byte("mysql.sql"),
		"db/mysql.sql":               testSQLiteBytes(t, "legacy-sqlite"),
	}
	archivePath := writeTestZip(t, entries)
	target := t.TempDir()
	dbDir := filepath.Join(target, "db")
	result, err := RestoreArchive(context.Background(), archivePath, dbDir, filepath.Join(target, "template"), false)
	if err != nil {
		t.Fatal(err)
	}
	if result.DatabaseDialect != database.DialectSQLite || result.DatabaseFile != "db/mysql.sql" {
		t.Fatalf("unexpected legacy result: %+v", result)
	}
	if !bytes.Equal(readFile(t, filepath.Join(dbDir, "mysql.sql")), entries["db/mysql.sql"]) {
		t.Fatal("legacy SQLite snapshot was not restored")
	}
}

func TestRestoreArchiveRejectsBadArchives(t *testing.T) {
	validEntries := validBackupEntries(t)
	validManifest := testManifestFor(validEntries, database.DialectSQLite, "db/sublink.db")

	cases := []struct {
		name    string
		build   func(t *testing.T) string
		wantErr string
	}{
		{
			name: "corrupt sqlite",
			build: func(t *testing.T) string {
				entries := copyTestEntries(validEntries)
				entries["db/sublink.db"] = []byte("not a database")
				manifest := testManifestFor(entries, database.DialectSQLite, "db/sublink.db")
				return writeTestArchiveWithManifest(t, entries, manifest)
			},
			wantErr: "SQLite 备份校验失败",
		},
		{
			name: "manifest mismatch",
			build: func(t *testing.T) string {
				entries := copyTestEntries(validEntries)
				entries["template/custom.yaml"] = []byte("tampered")
				return writeTestArchiveWithManifest(t, entries, validManifest)
			},
			wantErr: "备份校验失败",
		},
		{
			name: "unsupported top-level path",
			build: func(t *testing.T) string {
				entries := copyTestEntries(validEntries)
				entries["other/evil.txt"] = []byte("evil")
				return writeTestZip(t, entries)
			},
			wantErr: "不支持的顶层路径",
		},
		{
			name: "path traversal",
			build: func(t *testing.T) string {
				entries := copyTestEntries(validEntries)
				entries["../escape.txt"] = []byte("escape")
				return writeTestZip(t, entries)
			},
			wantErr: "非法路径",
		},
		{
			name: "empty mysql dump",
			build: func(t *testing.T) string {
				entries := map[string][]byte{
					"db/" + DatabaseBackupMarker: []byte("mysql.sql"),
					"db/mysql.sql":               []byte(""),
				}
				manifest := testManifestFor(entries, database.DialectMySQL, "db/mysql.sql")
				return writeTestArchiveWithManifest(t, entries, manifest)
			},
			wantErr: "SQL 导出文件为空",
		},
		{
			name: "mysql dump without sql",
			build: func(t *testing.T) string {
				entries := map[string][]byte{
					"db/" + DatabaseBackupMarker: []byte("mysql.sql"),
					"db/mysql.sql":               []byte("   \n\t"),
				}
				manifest := testManifestFor(entries, database.DialectMySQL, "db/mysql.sql")
				return writeTestArchiveWithManifest(t, entries, manifest)
			},
			wantErr: "不包含有效 SQL",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			archivePath := tc.build(t)
			target := t.TempDir()
			if _, err := RestoreArchive(context.Background(), archivePath, filepath.Join(target, "db"), filepath.Join(target, "template"), false); err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("expected error containing %q, got %v", tc.wantErr, err)
			}
		})
	}
}

func TestRestoreArchiveValidatesServerDumpsWithoutImporting(t *testing.T) {
	for _, tc := range []struct {
		name     string
		dialect  string
		fileName string
		content  string
	}{
		{
			name:     "mysql",
			dialect:  database.DialectMySQL,
			fileName: "mysql.sql",
			content:  "-- SublinkPro data backup v1 mysql\nCREATE TABLE sample (id int);\n",
		},
		{
			name:     "postgres",
			dialect:  database.DialectPostgres,
			fileName: "postgresql.sql",
			content:  "-- SublinkPro data backup v2 postgres\nCREATE TABLE sample (id int);\n",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			entries := map[string][]byte{
				"db/" + DatabaseBackupMarker: []byte(tc.fileName),
				"db/" + tc.fileName:          []byte(tc.content),
				"template/custom.yaml":       []byte("rules"),
			}
			manifest := testManifestFor(entries, tc.dialect, "db/"+tc.fileName)
			archivePath := writeTestArchiveWithManifest(t, entries, manifest)
			target := t.TempDir()
			dbDir := filepath.Join(target, "db")
			templateDir := filepath.Join(target, "template")
			result, err := RestoreArchive(context.Background(), archivePath, dbDir, templateDir, false)
			if err != nil {
				t.Fatal(err)
			}
			if result.DatabaseDialect != tc.dialect || result.DatabaseFile != "db/"+tc.fileName {
				t.Fatalf("unexpected result: %+v", result)
			}
			if got := string(readFile(t, filepath.Join(dbDir, tc.fileName))); got != tc.content {
				t.Fatalf("dump content changed: %q", got)
			}
		})
	}
}

func TestRestoreArchiveRejectsSymlinkEntry(t *testing.T) {
	path := filepath.Join(t.TempDir(), "symlink.zip")
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	writer := zip.NewWriter(file)
	header := &zip.FileHeader{Name: "db/link"}
	header.SetMode(os.ModeSymlink | 0o777)
	entry, err := writer.CreateHeader(header)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := entry.Write([]byte("target")); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	target := t.TempDir()
	if _, err := RestoreArchive(context.Background(), path, filepath.Join(target, "db"), filepath.Join(target, "template"), false); err == nil || !strings.Contains(err.Error(), "符号链接") {
		t.Fatalf("expected symlink rejection, got %v", err)
	}
}
