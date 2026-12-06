package workspace

import "context"

// resolveCode resolves by stable ID, reports incomplete coverage rather than
// guessing from a matching name. Bounded scans fail closed when exhausted.
const resolveCode = `def resolve(document_id):
    cursor = ""
    for i in range(40):
        page = camp.find("/", cursor=cursor, limit=50)
        for item in page["items"]:
            if item["id"] == document_id:
                return item["path"]
        cursor = page.get("cursor", "")
        if not cursor:
            break
    return ""
`

func (c *Client) Read(ctx context.Context, r ReadRequest) (ReadPage, error) {
	if r.Space == "" || r.DocumentID == "" || r.Line < 0 || r.Offset < 0 || r.Limit < 0 || r.Limit > 1000 {
		return nil, ErrInvalid
	}
	if r.Line == 0 {
		r.Line = 1
	}
	if r.Limit == 0 {
		r.Limit = 100
	}
	session, err := c.start(ctx, r.Space)
	if err != nil {
		return nil, err
	}
	code := dataCode(map[string]any{"id": r.DocumentID, "revision": r.Revision, "line": r.Line, "offset": r.Offset, "limit": r.Limit}) + resolveCode + `p = resolve(d["id"])
if p:
    result = camp.read(p, start_line=d["line"], limit=d["limit"], revision=d["revision"], line_offset=d["offset"])
else:
    result = {"error": "unresolved_id"}
result`
	out, err := c.run(ctx, session, "read", code)
	if err != nil {
		return nil, err
	}
	if out["error"] != nil {
		return nil, ErrInvalid
	}
	return out, nil
}

func (c *Client) CheckBinding(ctx context.Context, b Binding) error {
	if b.Validate() != nil {
		return ErrInvalid
	}
	if b.RootPath == "/" && b.RootDocumentID == "" {
		_, err := c.Map(ctx, MapRequest{Space: b.SpaceID, Path: "/"})
		return err
	}
	page, err := c.Read(ctx, ReadRequest{Space: b.SpaceID, DocumentID: b.RootDocumentID, Limit: 1})
	if err != nil {
		return err
	}
	rec, _ := page["record"].(map[string]any)
	if rec["path"] != b.RootPath {
		return ErrConflict
	}
	return nil
}

// CheckWritableBinding checks the space's advertised write action. The write
// operation still enforces the effective ACL on each concrete document path.
func (c *Client) CheckWritableBinding(ctx context.Context, b Binding) error {
	if err := c.CheckBinding(ctx, b); err != nil {
		return err
	}
	seen := map[string]bool{}
	cursor := ""
	for {
		page, err := c.Map(ctx, MapRequest{Cursor: cursor})
		if err != nil {
			return err
		}
		spaces, ok := page["spaces"].([]any)
		if !ok {
			return ErrInvalid
		}
		for _, entry := range spaces {
			space, _ := entry.(map[string]any)
			if space["id"] != b.SpaceID {
				continue
			}
			actions, _ := space["actions"].([]any)
			for _, action := range actions {
				if action == "write" {
					return nil
				}
			}
			return ErrDenied
		}
		cursor, _ = page["cursor"].(string)
		if cursor == "" {
			return ErrDenied
		}
		if seen[cursor] {
			return ErrUnavailable
		}
		seen[cursor] = true
	}
}

func (c *Client) Activity(ctx context.Context, space string) (map[string]any, error) {
	if space == "" {
		return nil, ErrInvalid
	}
	session, err := c.start(ctx, space)
	if err != nil {
		return nil, err
	}
	return c.run(ctx, session, "activity", "from camp_sdk import camp\ncamp.activity()")
}
