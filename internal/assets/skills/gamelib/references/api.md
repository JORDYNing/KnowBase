# Gamelib API contract

All paths below are relative to `GAMELIB_BASE_URL`, for example `https://knowledge.example.com/api/v1`. Authentication uses `X-API-Key: <GAMELIB_API_KEY>`. No extra Python packages are required.

| Operation | Method and path | Input |
| --- | --- | --- |
| List bases | `GET /knowledge-bases` | No pagination; only authorized bases |
| Base detail | `GET /knowledge-bases/{id}` | None |
| List knowledge | `GET /knowledge-bases/{id}/knowledge` | `page`, `page_size` query parameters |
| Knowledge detail | `GET /knowledge/{id}` | Includes `parse_status` and Markdown metadata when applicable |
| Parsed text | `GET /chunks/{knowledge_id}` | `page`, `page_size` query parameters |
| Upload file | `POST /knowledge-bases/{id}/knowledge/file` | Multipart `file`; optional comma-separated `tag_ids` field |
| Import webpage | `POST /knowledge-bases/{id}/knowledge/url` | JSON `url`; optional `title`, `tag_ids` |
| Create Markdown | `POST /knowledge-bases/{id}/knowledge/manual` | JSON `title`, `content`, `status`, optional `tag_ids` |
| Replace Markdown | `PUT /knowledge/manual/{id}` | JSON `title`, `content`, `status`; existing tags are retained |
| Delete item | `DELETE /knowledge/{id}` | None; deletion may finish asynchronously |
| Reparse | `POST /knowledge/{id}/reparse` | Empty JSON object; keeps stored processing configuration |
| Single-base raw recall | `POST /knowledge-bases/{id}/hybrid-search` | JSON `query_text`, `match_count` |
| Application search | `POST /knowledge-search` | JSON `query`, `knowledge_base_ids`, `match_count` |

The script escapes IDs as path segments. Search queries and Markdown content go in JSON bodies, never GET request bodies. JSON `tag_ids` is an array; the upload multipart field uses comma-separated IDs. Published Markdown uses `status: "publish"`; drafts use `status: "draft"`. The Markdown update service keeps existing tags, so the update command does not offer a tag override.

## Responses and pagination

Success envelopes generally contain `{"success":true,"data":...}`. Document and chunk lists include top-level `total`, `page`, and `page_size`; `data` is an array. `knowledge list` and `knowledge chunks` return one page by default. `--all` follows pages and returns a combined envelope. A finite `--max-pages` cap prevents unbounded pagination; reaching the cap before the final page is an error, not a partial success. Single-item reads return the complete server envelope, so original IDs, fields, references, and additional server metadata are preserved.

File upload, webpage import, published Markdown writes, and reparse enqueue work. Follow the returned `data.id`, then poll `GET /knowledge/{id}`. `pending`, `processing`, and `finalizing` continue; only `completed` is successful. `failed`, `cancelled`, `deleting`, an unknown status, a request error, or a timeout terminates the client. Existing server work is never cancelled by a client timeout. Drafts are saved with `status: "draft"` and are not submitted for parsing.

## Errors

The client uses exit code `0` for success, `2` for input/configuration errors, `3` for HTTP 401/403, `4` for other API or connection failures, and `5` for processing failure/timeout. Errors are JSON on stderr with `error` and `fix`. API keys are redacted from diagnostics. HTTP redirects are rejected so API credentials are not forwarded to another origin; configure the final API URL directly.

- 401: replace an invalid or expired key in the environment.
- 403: check both the key's retrieve/ingest capability and its knowledge-base allow-list, plus tenant permissions.
- 404: inspect `kb list` or `knowledge list` and use an existing ID.
- Connection/URL errors: check the API root, TLS certificate, network, and server health. Use HTTPS for a remote server.
- Parsing failures: inspect `knowledge get <id>` and the server's parser/model configuration. Retrying reparse is an explicit operation, never an automatic upload retry.

For command syntax and examples, run `python3 scripts/gamelib.py <command> --help` from the extracted skill directory. Global `--request-timeout` precedes the command; `--wait-timeout` bounds the whole polling operation including its HTTP requests.
