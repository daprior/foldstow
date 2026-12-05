package source

import (
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

// builtinMime wins over the OS mime database so results are the same on
// every platform (e.g. ".ts" is TypeScript here, not MPEG transport stream).
var builtinMime = map[string]string{
	// images
	"jpg": "image/jpeg", "jpeg": "image/jpeg", "png": "image/png", "gif": "image/gif",
	"webp": "image/webp", "avif": "image/avif", "heic": "image/heic", "heif": "image/heif",
	"bmp": "image/bmp", "tiff": "image/tiff", "tif": "image/tiff", "svg": "image/svg+xml",
	"ico": "image/x-icon", "psd": "image/vnd.adobe.photoshop", "raw": "image/x-raw",
	"cr2": "image/x-canon-cr2", "nef": "image/x-nikon-nef", "dng": "image/x-adobe-dng",
	// video
	"mp4": "video/mp4", "m4v": "video/x-m4v", "mkv": "video/x-matroska", "mov": "video/quicktime",
	"webm": "video/webm", "avi": "video/x-msvideo", "wmv": "video/x-ms-wmv", "mpg": "video/mpeg",
	"mpeg": "video/mpeg", "3gp": "video/3gpp", "ogv": "video/ogg", "mts": "video/mp2t",
	// audio
	"mp3": "audio/mpeg", "m4a": "audio/mp4", "aac": "audio/aac", "flac": "audio/flac",
	"wav": "audio/wav", "ogg": "audio/ogg", "oga": "audio/ogg", "opus": "audio/opus",
	"wma": "audio/x-ms-wma", "aiff": "audio/aiff", "aif": "audio/aiff", "mid": "audio/midi",
	// text & code
	"txt": "text/plain", "log": "text/plain", "md": "text/markdown", "markdown": "text/markdown",
	"csv": "text/csv", "tsv": "text/tab-separated-values", "html": "text/html", "htm": "text/html",
	"css": "text/css", "scss": "text/x-scss", "less": "text/x-less", "xml": "application/xml",
	"json": "application/json", "jsonl": "application/x-ndjson", "yaml": "application/yaml",
	"yml": "application/yaml", "toml": "application/toml", "ini": "text/plain", "cfg": "text/plain",
	"conf": "text/plain", "env": "text/plain", "go": "text/x-go", "mod": "text/plain", "sum": "text/plain",
	"ts": "text/typescript", "tsx": "text/tsx", "js": "text/javascript", "mjs": "text/javascript",
	"cjs": "text/javascript", "jsx": "text/jsx", "vue": "text/x-vue", "svelte": "text/x-svelte",
	"py": "text/x-python", "rb": "text/x-ruby", "rs": "text/x-rust", "java": "text/x-java",
	"kt": "text/x-kotlin", "swift": "text/x-swift", "c": "text/x-c", "h": "text/x-c",
	"cpp": "text/x-c++", "hpp": "text/x-c++", "cs": "text/x-csharp", "php": "text/x-php",
	"sh": "application/x-sh", "bash": "application/x-sh", "zsh": "application/x-sh",
	"fish": "text/plain", "ps1": "text/plain", "bat": "text/plain", "sql": "application/sql",
	"lua": "text/x-lua", "pl": "text/x-perl", "r": "text/x-r", "dart": "text/x-dart",
	"tex": "text/x-tex", "rst": "text/x-rst", "org": "text/x-org", "srt": "text/plain",
	"vtt": "text/vtt", "ics": "text/calendar", "vcf": "text/vcard", "m3u": "audio/x-mpegurl",
	"m3u8": "application/vnd.apple.mpegurl",
	// documents
	"pdf": "application/pdf", "doc": "application/msword",
	"docx": "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
	"xls":  "application/vnd.ms-excel",
	"xlsx": "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
	"ppt":  "application/vnd.ms-powerpoint",
	"pptx": "application/vnd.openxmlformats-officedocument.presentationml.presentation",
	"odt":  "application/vnd.oasis.opendocument.text", "ods": "application/vnd.oasis.opendocument.spreadsheet",
	"odp": "application/vnd.oasis.opendocument.presentation", "rtf": "application/rtf",
	"epub": "application/epub+zip", "mobi": "application/x-mobipocket-ebook",
	"pages": "application/vnd.apple.pages", "numbers": "application/vnd.apple.numbers",
	"key": "application/vnd.apple.keynote",
	// archives & binaries
	"zip": "application/zip", "gz": "application/gzip", "tgz": "application/gzip",
	"tar": "application/x-tar", "bz2": "application/x-bzip2", "xz": "application/x-xz",
	"zst": "application/zstd", "7z": "application/x-7z-compressed", "rar": "application/vnd.rar",
	"dmg": "application/x-apple-diskimage", "iso": "application/x-iso9660-image",
	"exe": "application/vnd.microsoft.portable-executable", "msi": "application/x-msi",
	"deb": "application/vnd.debian.binary-package", "rpm": "application/x-rpm",
	"apk": "application/vnd.android.package-archive", "jar": "application/java-archive",
	"wasm": "application/wasm", "bin": "application/octet-stream",
	"sqlite": "application/vnd.sqlite3", "db": "application/vnd.sqlite3",
	"woff": "font/woff", "woff2": "font/woff2", "ttf": "font/ttf", "otf": "font/otf",
}

// MimeDir is the mime type reported for directories.
const MimeDir = "inode/directory"

// Ext returns the lowercase extension of name without the dot. A leading dot
// alone (".bashrc") does not count as an extension.
func Ext(name string) string {
	e := filepath.Ext(name)
	if e == "" || e == name {
		return ""
	}
	return strings.ToLower(strings.TrimPrefix(e, "."))
}

// MimeByExt returns the mime type for an extension (without dot), or "" when
// unknown. Parameters such as "; charset=utf-8" are stripped.
func MimeByExt(ext string) string {
	if ext == "" {
		return ""
	}
	if m, ok := builtinMime[ext]; ok {
		return m
	}
	m := mime.TypeByExtension("." + ext)
	if m == "" {
		return ""
	}
	return stripParams(m)
}

func stripParams(m string) string {
	if i := strings.IndexByte(m, ';'); i >= 0 {
		m = m[:i]
	}
	return strings.TrimSpace(m)
}

// sniffMime reads the first 512 bytes of a file and guesses its content type.
func sniffMime(abs string) string {
	f, err := os.Open(abs)
	if err != nil {
		return "application/octet-stream"
	}
	defer f.Close()
	buf := make([]byte, 512)
	n, err := io.ReadFull(f, buf)
	if err != nil && err != io.ErrUnexpectedEOF && err != io.EOF {
		return "application/octet-stream"
	}
	if n == 0 {
		return "application/octet-stream"
	}
	return stripParams(http.DetectContentType(buf[:n]))
}

// DetectMime returns the mime type for a regular file: by extension first,
// sniffed from the first 512 bytes when the extension is unknown.
func DetectMime(abs, name string) string {
	if m := MimeByExt(Ext(name)); m != "" {
		return m
	}
	return sniffMime(abs)
}

// IsText reports whether a mime type is textual (used to add a charset).
func IsText(m string) bool {
	return strings.HasPrefix(m, "text/") ||
		m == "application/json" || m == "application/xml" || m == "application/yaml" ||
		m == "application/toml" || m == "application/x-sh" || m == "application/sql" ||
		m == "application/x-ndjson" || m == "image/svg+xml"
}
