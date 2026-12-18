package model

// AssetReader is the minimal view of packaged SPA assets needed by the server.
type AssetReader interface {
	Has(name string) bool
	ReadFile(name string) ([]byte, error)
}

type ServerConfig struct {
	Host string
	Port int
}

type Features struct {
	Upload              bool `json:"upload"`
	PrivateFiles        bool `json:"privateFiles"`
	HomePage            bool `json:"homePage"`
	PublicTrafficLimits bool `json:"publicTrafficLimits"`
}

type Config struct {
	Server      ServerConfig
	Features    Features
	Directories Directories
}

type Directories struct {
	Public   *string
	Upload   string
	Incoming string
	Private  string
}

type RuntimePaths struct {
	DataRoot       string
	PublicDir      string
	PublicEmbedded bool
	FilesDir       string
	IncomingDir    string
	PrivateDir     string
	SpaShellPath   string
	NotFoundPath   string
}

type RuntimeConfig struct {
	Server     ServerConfig
	Features   Features
	Paths      RuntimePaths
	ConfigPath string
	Assets     AssetReader
}

type FileEntry struct {
	Name        string `json:"name"`
	IsDirectory bool   `json:"isDirectory"`
}

type SearchQuery struct {
	FileName   string `json:"file_name"`
	CurrentDir string `json:"current_dir"`
}

type SearchResult struct {
	FileName     string `json:"file_name"`
	FilePath     string `json:"file_path"`
	RelativePath string `json:"relative_path"`
}

type SearchResponse struct {
	Query   SearchQuery    `json:"query"`
	Results []SearchResult `json:"results"`
	Count   int            `json:"count"`
}

type MarkdownResponse struct {
	Content  string `json:"content"`
	Filename string `json:"filename"`
	Path     string `json:"path"`
}

type MkdirResponse struct {
	Created      bool   `json:"created"`
	RelativePath string `json:"relativePath"`
}

type UploadFile struct {
	FieldName    string `json:"fieldname"`
	OriginalName string `json:"originalname"`
	Encoding     string `json:"encoding"`
	MimeType     string `json:"mimetype"`
	Destination  string `json:"destination"`
	Filename     string `json:"filename"`
	Path         string `json:"path"`
	Size         int64  `json:"size"`
}

type UploadResponse struct {
	Message      string     `json:"message"`
	File         UploadFile `json:"file"`
	RelativePath string     `json:"relativePath,omitempty"`
	URL          string     `json:"url,omitempty"`
}
