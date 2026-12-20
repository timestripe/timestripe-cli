# Standalone file upload proposal

**Blocked on server support.** The published [v3 schema](https://timestripe.com/api/v3/schema/)
offers POST to `/comments/{id}/attachments/` and `/goals/{id}/attachments/`.
Both append Markdown to an existing object. Neither guarantees a URL in the
201 response. Clients composing a complete comment before publishing need a
separate operation. Creating a temporary comment can trigger notifications
and expose incomplete content.

## Proposed minimum contract

- `POST /api/v3/uploads/` with the same bearer authentication and write permissions
  as v3 attachments (OAuth or API key). No browser session or cookies.
- `multipart/form-data` with one required binary `file` part including its
  filename and media type. Include a required `goal_id` for access control
  if file visibility is inherited from the destination goal.
- Return `201 application/json` with `{"url":"https://example.org/uploads/chart.png"}`.
  The absolute HTTPS URL must be safe to embed in Markdown and durable for
  the lifetime of the reference. Authorized recipients must be able to load
  it without the uploader's credentials. Document visibility, retention for
  unreferenced uploads, size limits and allowed types.
- Do not create or edit a goal or comment, or send notifications.
- Use v3 errors for invalid input (400), invalid credentials (401), denied
  access (403), oversized files (413) and unsupported media types (415).

Once the endpoint is documented, a standalone CLI command can return the URL
directly. Verify in a test workspace that a second authorized account can
render an image and download a file, and that access follows the documented
visibility rules.
