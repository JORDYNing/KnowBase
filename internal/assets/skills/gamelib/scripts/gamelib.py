#!/usr/bin/env python3
"""Gamelib knowledge client. Python standard library only; all output is JSON."""

import argparse
import http.client
import io
import json
import math
import mimetypes
import os
from pathlib import Path
import socket
import sys
import time
import urllib.error
import urllib.parse
import urllib.request
import uuid


class ClientError(Exception):
    def __init__(self, message, fix, code=4):
        super().__init__(message)
        self.fix = fix
        self.code = code


class Parser(argparse.ArgumentParser):
    def error(self, message):
        raise ClientError(message, "Run this command with --help for valid arguments.", 2)


class NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, req, fp, code, msg, headers, newurl):
        return None


class RequestDeadline:
    """One wall-clock budget shared by response headers and every body read."""
    def __init__(self, seconds):
        self.expires = time.monotonic() + seconds

    def remaining(self):
        remaining = self.expires - time.monotonic()
        if remaining <= 0:
            raise TimeoutError("The HTTP request exceeded its total time budget.")
        return remaining


class DeadlineReader(io.RawIOBase):
    def __init__(self, raw, sock, deadline):
        super().__init__()
        self.raw, self.sock, self.deadline = raw, sock, deadline

    def readable(self):
        return True

    def readinto(self, buffer):
        # Raw SocketIO performs one receive. Re-arm before *every* receive so
        # trickling headers, chunk framing, or a body cannot renew the budget.
        self.sock.settimeout(self.deadline.remaining())
        count = self.raw.readinto(buffer)
        self.deadline.remaining()
        return count

    def close(self):
        try:
            self.raw.close()
        finally:
            super().close()


class DeadlineResponse(http.client.HTTPResponse):
    def __init__(self, sock, deadline, **kwargs):
        super().__init__(sock, **kwargs)
        # HTTPResponse normally uses an idle socket timeout. Wrap its unbuffered
        # SocketIO instead, retaining http.client's HTTP/chunked/TLS handling.
        self.fp = io.BufferedReader(DeadlineReader(self.fp.detach(), sock, deadline))


def deadline_connection(connection_type, host, deadline, **kwargs):
    connection = connection_type(host, **kwargs)
    connection.response_class = lambda sock, **options: DeadlineResponse(sock, deadline, **options)
    return connection


class DeadlineHTTPHandler(urllib.request.HTTPHandler):
    def __init__(self, deadline):
        super().__init__()
        self.deadline = deadline

    def http_open(self, request):
        return self.do_open(lambda host, **kwargs: deadline_connection(
            http.client.HTTPConnection, host, self.deadline, **kwargs), request)


class DeadlineHTTPSHandler(urllib.request.HTTPSHandler):
    def __init__(self, deadline):
        super().__init__()
        self.deadline = deadline

    def https_open(self, request):
        return self.do_open(lambda host, **kwargs: deadline_connection(
            http.client.HTTPSConnection, host, self.deadline, **kwargs), request, context=self._context)


def read_response(response, deadline):
    parts = []
    while True:
        deadline.remaining()
        block = response.read1(65536)
        deadline.remaining()
        if not block:
            return b"".join(parts)
        parts.append(block)


def positive_int(value):
    try:
        result = int(value)
        if result > 0:
            return result
    except ValueError:
        pass
    raise argparse.ArgumentTypeError("must be a positive integer")


def positive_float(value):
    try:
        result = float(value)
        if math.isfinite(result) and result > 0:
            return result
    except ValueError:
        pass
    raise argparse.ArgumentTypeError("must be a finite positive number")


def segment(value):
    if not value.strip() or value in (".", ".."):
        raise ClientError("An ID is empty or invalid.", "Use an ID from kb list or knowledge list.", 2)
    return urllib.parse.quote(value, safe="")


class Client:
    def __init__(self, timeout=30):
        self.base_url = os.environ.get("GAMELIB_BASE_URL", "").rstrip("/")
        self.key = os.environ.get("GAMELIB_API_KEY", "")
        try:
            parsed = urllib.parse.urlsplit(self.base_url)
            valid = (parsed.scheme in ("http", "https") and parsed.hostname
                     and parsed.path.endswith("/api/v1") and not parsed.query
                     and not parsed.fragment and not parsed.username and not parsed.password)
            parsed.port
        except ValueError:
            valid = False
        if not valid:
            raise ClientError("GAMELIB_BASE_URL is missing or invalid.",
                              "Set it to the final HTTP(S) API root, including /api/v1 and no credentials/query.", 2)
        self.timeout = timeout

    def request(self, method, path, payload=None, query=None, content_type=None, timeout=None):
        if not self.key:
            raise ClientError("GAMELIB_API_KEY is missing.", "Set it to a tenant API key from Gamelib settings.", 2)
        if any(ord(char) < 33 or ord(char) > 126 for char in self.key):
            raise ClientError("GAMELIB_API_KEY contains invalid header characters.",
                              "Copy the key again without whitespace, control characters, or non-ASCII characters.", 2)
        url = self.base_url + path
        if query:
            url += "?" + urllib.parse.urlencode(query)
        body = payload
        if payload is not None and not isinstance(payload, bytes):
            body = json.dumps(payload, ensure_ascii=False).encode("utf-8")
            content_type = "application/json"
        headers = {"X-API-Key": self.key, "Accept": "application/json"}
        if content_type:
            headers["Content-Type"] = content_type
        request = urllib.request.Request(url, data=body, headers=headers, method=method)
        deadline = RequestDeadline(timeout if timeout is not None else self.timeout)
        opener = urllib.request.build_opener(NoRedirect(), DeadlineHTTPHandler(deadline), DeadlineHTTPSHandler(deadline))
        try:
            with opener.open(request, timeout=deadline.remaining()) as response:
                raw = read_response(response, deadline)
        except urllib.error.HTTPError as exc:
            fixes = {
                401: "Set GAMELIB_API_KEY to a valid, unexpired tenant key.",
                403: "Check the API key capability (retrieve/ingest), knowledge-base scope, and tenant permissions.",
                404: "Use kb list or knowledge list to find an existing, authorized ID.",
            }
            if 300 <= exc.code < 400:
                fix = "Set GAMELIB_BASE_URL to the final API URL; redirects are rejected to protect credentials."
            else:
                fix = fixes.get(exc.code, "Check the request parameters and server logs; do not retry writes blindly.")
            try:
                detail = json.loads(read_response(exc, deadline).decode("utf-8"))
                message = detail.get("message") or detail.get("error") or exc.reason
            except (ValueError, UnicodeError, AttributeError, TimeoutError, OSError, http.client.HTTPException):
                message = exc.reason
            finally:
                exc.close()
            raise ClientError("HTTP %s: %s" % (exc.code, message), fix,
                              3 if exc.code in (401, 403) else 4) from None
        except (urllib.error.URLError, TimeoutError, socket.timeout, OSError, http.client.HTTPException) as exc:
            raise ClientError("Gamelib request failed: %s" % exc,
                              "Check GAMELIB_BASE_URL, TLS, network, and server availability; inspect writes before retrying.") from None
        except (ValueError, UnicodeError):
            raise ClientError("The API URL or request headers are invalid.",
                              "Check GAMELIB_BASE_URL and copy GAMELIB_API_KEY again without extra characters.", 2) from None
        if not raw:
            return {"success": True}
        try:
            result = json.loads(raw)
        except (ValueError, UnicodeError):
            raise ClientError("The API returned invalid JSON.", "Check GAMELIB_BASE_URL and the server or proxy response.") from None
        if not isinstance(result, dict):
            raise ClientError("The API returned an unexpected response.", "Use the Gamelib /api/v1 endpoint.")
        if result.get("success") is False:
            raise ClientError(str(result.get("message") or result.get("error") or "The API reported failure."),
                              "Check request parameters, API key permissions, and server logs.")
        return result

    def pages(self, path, page=1, page_size=50, all_pages=False, max_pages=10000):
        items = []
        first_page = page
        for _ in range(max_pages):
            result = self.request("GET", path, query={"page": page, "page_size": page_size})
            if not all_pages:
                return result
            data = result.get("data")
            if not isinstance(data, list):
                raise ClientError("List response has no data array.", "Check the server version and endpoint.")
            # Honor the server's page size (it may clamp the requested value).
            actual_size = result.get("page_size", page_size)
            actual_page = result.get("page", page)
            if not isinstance(actual_size, int) or actual_size < 1 or actual_page != page:
                raise ClientError("The server returned inconsistent pagination.", "Inspect the list response or request one page explicitly.")
            items.extend(data)
            total = result.get("total")
            if not data or (isinstance(total, int) and page * actual_size >= total) or (total is None and len(data) < actual_size):
                return {"success": True, "data": items, "total": total if total is not None else len(items),
                        "first_page": first_page, "last_page": page}
            page += 1
        raise ClientError("Pagination reached --max-pages before completing.",
                          "Increase --max-pages or request a smaller explicit page range; no partial result was emitted.")

    def wait(self, knowledge_id, timeout, interval):
        deadline = time.monotonic() + timeout

        def timed_out():
            return ClientError("Parsing timed out for %s." % knowledge_id,
                               "Run knowledge get %s to inspect progress; the server job was not cancelled." % knowledge_id, 5)

        while True:
            remaining = deadline - time.monotonic()
            if remaining <= 0:
                raise timed_out()
            try:
                result = self.request("GET", "/knowledge/" + segment(knowledge_id), timeout=min(self.timeout, remaining))
            except (ClientError, TimeoutError):
                if time.monotonic() >= deadline:
                    raise timed_out() from None
                raise
            if time.monotonic() >= deadline:
                raise timed_out()
            data = result.get("data")
            status = data.get("parse_status") if isinstance(data, dict) else None
            if status == "completed":
                return result
            if status in ("failed", "cancelled", "deleting"):
                raise ClientError("Parsing is %s for %s." % (status, knowledge_id),
                                  "Inspect knowledge get %s and its parser/model settings before explicitly reparsing." % knowledge_id, 5)
            if status not in ("pending", "processing", "finalizing"):
                raise ClientError("Unexpected parse_status %r for %s." % (status, knowledge_id),
                                  "Inspect knowledge get; drafts are not submitted for parsing.", 5)
            time.sleep(min(interval, max(0, deadline - time.monotonic())))


def read_content(path):
    try:
        return sys.stdin.read() if path == "-" else Path(path).read_text(encoding="utf-8")
    except (OSError, UnicodeError) as exc:
        raise ClientError("Cannot read Markdown content: %s" % exc,
                          "Use a readable UTF-8 --content-file path, or - for stdin.", 2) from None


def multipart(file_path, tag_ids):
    try:
        file = Path(file_path)
        content = file.read_bytes()
    except OSError as exc:
        raise ClientError("Cannot read upload file: %s" % exc, "Choose an existing readable file.", 2) from None
    boundary = "gamelib-" + uuid.uuid4().hex
    name = file.name.replace('"', "_").replace("\\", "_").replace("\r", "_").replace("\n", "_")
    content_type = mimetypes.guess_type(name)[0] or "application/octet-stream"
    parts = []
    if tag_ids:
        parts.append(("--%s\r\nContent-Disposition: form-data; name=\"tag_ids\"\r\n\r\n%s\r\n" %
                      (boundary, ",".join(tag_ids))).encode("utf-8"))
    parts.append(("--%s\r\nContent-Disposition: form-data; name=\"file\"; filename=\"%s\"\r\nContent-Type: %s\r\n\r\n" %
                  (boundary, name, content_type)).encode("utf-8"))
    parts.extend([content, ("\r\n--%s--\r\n" % boundary).encode("ascii")])
    return b"".join(parts), "multipart/form-data; boundary=" + boundary


def write_options(parser, markdown=False):
    parser.add_argument("--dry-run", action="store_true", help="Print a request preview without changing server state")
    parser.add_argument("--wait", action="store_true", help="Wait for parsing to complete after submission")
    parser.add_argument("--wait-timeout", type=positive_float, default=300, help="Maximum total polling seconds (default: 300)")
    parser.add_argument("--poll-interval", type=positive_float, default=2, help="Polling interval in seconds (default: 2)")
    if markdown:
        parser.add_argument("--title", required=True, help="Markdown document title")
        parser.add_argument("--content-file", required=True, help="UTF-8 Markdown path, or - for stdin")
        parser.add_argument("--draft", action="store_true", help="Save without publishing/indexing; incompatible with --wait")


def pagination_options(parser):
    parser.add_argument("--page", type=positive_int, default=1, help="First page, starting at 1 (default: 1)")
    parser.add_argument("--page-size", type=positive_int, default=50, help="Requested page size; server may clamp it (default: 50)")
    parser.add_argument("--all", action="store_true", help="Read every remaining page and combine results")
    parser.add_argument("--max-pages", type=positive_int, default=10000, help="Maximum pages for --all (default: 10000)")


def parser():
    p = Parser(description=__doc__, epilog="Environment: GAMELIB_BASE_URL (including /api/v1), GAMELIB_API_KEY.\n"
               "Examples:\n  gamelib.py kb list\n  gamelib.py knowledge upload BASE report.pdf --wait\n"
               "  gamelib.py search-all 'release plan' --kb-id BASE1 --kb-id BASE2",
               formatter_class=argparse.RawDescriptionHelpFormatter)
    p.add_argument("--request-timeout", type=positive_float, default=30, help="HTTP timeout seconds; place before the command (default: 30)")
    top = p.add_subparsers(dest="command", required=True)
    kb = top.add_parser("kb", help="Browse authorized knowledge bases", description="Browse authorized Gamelib knowledge bases.")
    kb_sub = kb.add_subparsers(dest="action", required=True)
    kb_sub.add_parser("list", help="List authorized bases", description="List bases visible to this API key.")
    kb_get = kb_sub.add_parser("get", help="Inspect a base", description="Inspect a base from kb list.")
    kb_get.add_argument("id", help="Knowledge-base ID")
    knowledge = top.add_parser("knowledge", help="Read and maintain documents", description="Read and maintain Gamelib documents by explicit ID.")
    actions = knowledge.add_subparsers(dest="action", required=True)
    for action, description in (("list", "List documents in a base"), ("get", "Read document details"),
                                ("chunks", "Read parsed document text"), ("delete", "Delete one explicit document"),
                                ("reparse", "Replace existing chunks and indexes by parsing again"),
                                ("wait", "Wait for a document to finish parsing")):
        a = actions.add_parser(action, help=description, description=description + ".")
        a.add_argument("id", help="Knowledge-base ID" if action == "list" else "Knowledge ID")
        if action in ("list", "chunks"):
            pagination_options(a)
        if action in ("reparse", "wait"):
            write_options(a)
        if action == "delete":
            a.add_argument("--dry-run", action="store_true", help="Preview deletion without sending a request")
    for action, description in (("upload", "Upload a file"), ("import-url", "Import a public webpage"),
                                ("create", "Create a Markdown document"), ("update", "Replace an existing Markdown document")):
        a = actions.add_parser(action, help=description, description=description + ".")
        a.add_argument("id", help="Knowledge ID" if action == "update" else "Knowledge-base ID")
        if action == "upload":
            a.add_argument("file", help="Local file path")
        if action == "import-url":
            a.add_argument("url", help="Public HTTP(S) URL")
            a.add_argument("--title", help="Optional document title")
        if action != "update":
            a.add_argument("--tag-id", action="append", default=[], help="Tag ID; may be repeated")
        write_options(a, markdown=action in ("create", "update"))
    for command, description in (("search", "Search one base with raw hybrid recall"),
                                 ("search-all", "Search bases with the application retrieval/rerank pipeline")):
        a = top.add_parser(command, help=description, description=description + ".")
        if command == "search":
            a.add_argument("id", help="Knowledge-base ID")
        else:
            a.add_argument("--kb-id", action="append", required=True, help="Target base ID; repeat for multiple bases")
        a.add_argument("query", help="Search question")
        a.add_argument("--match-count", type=positive_int, default=10, help="Maximum requested results (default: 10)")
    return p


def execute(args):
    c = Client(args.request_timeout)
    if args.command == "kb":
        return c.request("GET", "/knowledge-bases" + ("/" + segment(args.id) if args.action == "get" else ""))
    if args.command in ("search", "search-all"):
        if not args.query.strip():
            raise ClientError("The search query is empty.", "Provide a nonempty search question.", 2)
        if args.command == "search":
            return c.request("POST", "/knowledge-bases/" + segment(args.id) + "/hybrid-search",
                             {"query_text": args.query, "match_count": args.match_count})
        return c.request("POST", "/knowledge-search", {"query": args.query,
                         "knowledge_base_ids": list(dict.fromkeys(args.kb_id)), "match_count": args.match_count})
    action, identifier = args.action, segment(args.id)
    path = "/knowledge/" + identifier
    if action == "get":
        return c.request("GET", path)
    if action in ("list", "chunks"):
        path = "/knowledge-bases/" + identifier + "/knowledge" if action == "list" else "/chunks/" + identifier
        return c.pages(path, args.page, args.page_size, args.all, args.max_pages)
    if action == "wait":
        if args.dry_run:
            return {"dry_run": True, "method": "GET", "url": c.base_url + path, "wait_timeout": args.wait_timeout}
        return c.wait(args.id, args.wait_timeout, args.poll_interval)
    method, payload, content_type = "POST", None, None
    if action == "delete":
        method = "DELETE"
    elif action == "reparse":
        path += "/reparse"
        payload = {}
    elif action in ("create", "update"):
        if args.draft and args.wait:
            raise ClientError("Draft documents cannot be polled for parsing.", "Remove --wait or --draft.", 2)
        payload = {"title": args.title, "content": read_content(args.content_file),
                   "status": "draft" if args.draft else "publish"}
        if getattr(args, "tag_id", None):
            payload["tag_ids"] = args.tag_id
        if action == "create":
            path = "/knowledge-bases/" + identifier + "/knowledge/manual"
        else:
            method, path = "PUT", "/knowledge/manual/" + identifier
    elif action == "import-url":
        path = "/knowledge-bases/" + identifier + "/knowledge/url"
        try:
            parsed_url = urllib.parse.urlsplit(args.url)
            valid_url = parsed_url.scheme in ("http", "https") and parsed_url.hostname
            parsed_url.port
        except ValueError:
            valid_url = False
        if not valid_url:
            raise ClientError("The import URL is invalid.", "Use a public HTTP(S) webpage URL.", 2)
        payload = {"url": args.url}
        if args.title:
            payload["title"] = args.title
        if args.tag_id:
            payload["tag_ids"] = args.tag_id
    elif action == "upload":
        path = "/knowledge-bases/" + identifier + "/knowledge/file"
        if not args.dry_run:
            payload, content_type = multipart(args.file, args.tag_id)
    if args.dry_run:
        preview = {"dry_run": True, "method": method, "url": c.base_url + path}
        if action == "upload":
            preview["multipart"] = {"file": args.file, "tag_ids": ",".join(args.tag_id)}
        elif payload is not None:
            preview["body"] = payload
        return preview
    result = c.request(method, path, payload, content_type=content_type)
    if getattr(args, "wait", False):
        data = result.get("data")
        knowledge_id = data.get("id") if isinstance(data, dict) else None
        if not knowledge_id:
            raise ClientError("Write succeeded but returned no knowledge ID to poll.",
                              "Use knowledge list to inspect the item before retrying.")
        return c.wait(knowledge_id, args.wait_timeout, args.poll_interval)
    return result


def main(argv=None):
    try:
        result = execute(parser().parse_args(argv))
        print(json.dumps(result, ensure_ascii=False))
        return 0
    except ClientError as exc:
        diagnostic = {"error": str(exc), "fix": exc.fix}
        key = os.environ.get("GAMELIB_API_KEY", "")
        if key:
            diagnostic = {field: value.replace(key, "[REDACTED]") for field, value in diagnostic.items()}
        print(json.dumps(diagnostic, ensure_ascii=False), file=sys.stderr)
        return exc.code
    except (ValueError, UnicodeError, TimeoutError):
        # Guard the CLI boundary without echoing potentially secret input.
        print(json.dumps({"error": "Invalid input or an expired request deadline.",
                          "fix": "Check the URL and environment values, then inspect server state before retrying writes."}), file=sys.stderr)
        return 2
    except KeyboardInterrupt:
        print(json.dumps({"error": "Interrupted.", "fix": "Inspect the item before retrying a write; the server job may still run."}), file=sys.stderr)
        return 130


if __name__ == "__main__":
    sys.exit(main())
