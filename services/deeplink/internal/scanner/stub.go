package scanner

// Resolver is an optional auto-resolver (Playwright etc.). MVP uses Stub only.
type Result struct {
	FolderID string
	Status   string // ok | needs_review | not_found | ...
	Detail   string
}

// Resolver locates a folder_id for a relative path inside a share.
type Resolver interface {
	// Resolve is intentionally unimplemented for full crawl in MVP.
	Resolve(shareID, rootFolderID, pwd, dirRelPath string) (Result, error)
}

// Stub always defers to human review — semi-automatic MVP default.
type Stub struct{}

func (Stub) Resolve(shareID, rootFolderID, pwd, dirRelPath string) (Result, error) {
	return Result{
		Status: "needs_review",
		Detail: "automation stub: open share URL and fill folder_id via export/commit",
	}, nil
}
