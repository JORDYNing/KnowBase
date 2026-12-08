#!/usr/bin/env python3
"""Preview configuration migrations; write only explicitly requested new files."""
import argparse
import copy
import hashlib
import json
import os
from pathlib import Path
import re
import sys

PROMPT_FIELDS = {
    "system_prompt", "context_template", "rewrite_prompt_system",
    "rewrite_prompt_user", "fallback_prompt", "fallback_response",
}
FOLLOW_UP = "question_suggestions.follow_ups.additional_instruction"
ENV_ASSIGNMENT = re.compile(r"^(\s*(?:export\s+)?)([A-Za-z_][A-Za-z0-9_]*)(\s*=)(.*)$")


def load_json(path):
    return json.loads(Path(path).read_text(encoding="utf-8"))


def digest(text):
    return hashlib.sha256(text.encode("utf-8")).hexdigest()


def identity(item):
    if (not isinstance(item, dict) or not isinstance(item.get("id"), str)
            or not item["id"] or type(item.get("tenant_id")) is not int
            or item["tenant_id"] < 0):
        raise ValueError("each record needs a nonempty id and integer tenant_id")
    return item["tenant_id"], item["id"]


def records(path):
    data = load_json(path)
    if not isinstance(data, list):
        raise ValueError("agent export must be a JSON array")
    index = {}
    for row in data:
        key = identity(row)
        if key in index or not isinstance(row.get("config"), dict):
            raise ValueError("duplicate agent identity or invalid config object")
        index[key] = row
    return data, index


def allowed_path(path):
    return isinstance(path, str) and (
        path in PROMPT_FIELDS or path == FOLLOW_UP
        or (path.startswith("intent_prompts.") and path.count(".") == 1
            and len(path) > len("intent_prompts.")))


def field(config, path):
    if not allowed_path(path):
        raise ValueError("manifest path is outside the prompt field allowlist")
    parts = path.split(".")
    node = config
    for part in parts[:-1]:
        if not isinstance(node, dict) or not isinstance(node.get(part), dict):
            raise ValueError("manifest path does not exist in agent config")
        node = node[part]
    if parts[-1] not in node or not isinstance(node[parts[-1]], str):
        raise ValueError("manifest target must be an existing string prompt")
    return node, parts[-1]


def prompt_paths(config):
    paths = set(PROMPT_FIELDS) | {FOLLOW_UP}
    if isinstance(config.get("intent_prompts"), dict):
        paths.update("intent_prompts." + key for key in config["intent_prompts"])
    for path in sorted(paths):
        try:
            node, key = field(config, path)
        except ValueError:
            continue
        yield path, node[key]


def inspect_agents(args):
    data, _ = records(args.input)
    terms = load_json(args.terms)
    if not isinstance(terms, list) or not terms or any(
            not isinstance(term, str) or not term for term in terms):
        raise ValueError("terms must be a nonempty JSON array of literal strings")
    terms = [term.casefold() for term in terms]
    return [{"id": row["id"], "tenant_id": row["tenant_id"], "path": path,
             "before_sha256": digest(value)}
            for row in data for path, value in prompt_paths(row["config"])
            if any(term in value.casefold() for term in terms)]


def migrate_agents(args):
    data, index = records(args.input)
    patches = load_json(args.manifest)
    if not isinstance(patches, list):
        raise ValueError("manifest must be a JSON array")
    seen, preview = set(), []
    result = copy.deepcopy(data)
    targets = {identity(row): row for row in result}
    for patch in patches:
        key = identity(patch)
        path = patch.get("path")
        if not allowed_path(path) or not isinstance(patch.get("after"), str):
            raise ValueError("invalid manifest path or replacement type")
        if (key, path) in seen:
            raise ValueError("duplicate manifest target")
        seen.add((key, path))
        if key not in index:
            raise ValueError("manifest agent is absent from export")
        node, name = field(index[key]["config"], path)
        before = patch.get("before_sha256", "")
        if not isinstance(before, str) or not re.fullmatch(r"[0-9a-fA-F]{64}", before):
            raise ValueError("invalid before_sha256")
        if digest(node[name]) != before.lower():
            raise ValueError("prompt hash mismatch; refresh export and review manifest")
        target, name = field(targets[key]["config"], path)
        if target[name] != patch["after"]:
            target[name] = patch["after"]
            preview.append({"id": patch["id"], "tenant_id": patch["tenant_id"], "path": path})
    return json.dumps(result, ensure_ascii=False, indent=2) + "\n", preview


def quoted_value_ends(text, quote):
    escaped = False
    for char in text:
        if char == quote and not escaped:
            return True
        escaped = char == "\\" and not escaped if quote == '"' else False
    return False


def migrate_env(args):
    source, target = args.source_prefix.rstrip("_"), args.target_prefix.rstrip("_")
    if not all(re.fullmatch(r"[A-Z][A-Z0-9_]*", value) for value in (source, target)):
        raise ValueError("prefixes must be uppercase environment variable prefixes")
    drops = set(args.drop_key)
    if any(not re.fullmatch(r"[A-Za-z_][A-Za-z0-9_]*", key) for key in drops):
        raise ValueError("drop-key must be an exact environment variable name")
    lines = Path(args.input).read_bytes().decode("utf-8").splitlines(keepends=True)
    entries, keys, quote, current = [], set(), None, None
    for line in lines:
        if quote is not None:
            current[2] += line
            if quoted_value_ends(line, quote):
                quote = None
            continue
        match = ENV_ASSIGNMENT.match(line.rstrip("\r\n"))
        if not match:
            entries.append([None, None, line])
            continue
        key = match[2]
        if key in keys:
            raise ValueError("duplicate environment key; resolve precedence before migration")
        keys.add(key)
        renamed = target + key[len(source):] if key == source or key.startswith(source + "_") else key
        current = [key, renamed, line]
        entries.append(current)
        value = match[4].lstrip()
        if value[:1] in ("'", '"') and not quoted_value_ends(value[1:], value[0]):
            quote = value[0]
    if quote is not None:
        raise ValueError("unterminated quoted environment value")
    changed = {old for old, new, _ in entries if old is not None and old != new} | drops
    if changed:
        reference = re.compile(r"\$(?:\{[!#]?)?(" + "|".join(map(re.escape, changed)) + r")(?![A-Za-z0-9_])")
        if any(old not in drops and reference.search(text) for old, _, text in entries if old is not None):
            raise ValueError("value references a renamed or dropped environment key; resolve references explicitly")
    targets, output, preview = set(), [], []
    for old, new, text in entries:
        if old in drops:
            preview.append({"key": old, "action": "drop"})
            continue
        if old is not None:
            if new in targets:
                raise ValueError("environment target key conflict; no output written")
            targets.add(new)
            if old != new:
                match = ENV_ASSIGNMENT.match(text.splitlines()[0])
                start = match.start(2)
                text = text[:start] + new + text[start + len(old):]
                preview.append({"key": old, "target": new, "action": "rename"})
        output.append(text)
    return "".join(output), preview


def write_new(path, source, text):
    destination = Path(path)
    if destination.resolve() == Path(source).resolve():
        raise ValueError("output must differ from input")
    descriptor = os.open(destination, os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600)
    try:
        os.fchmod(descriptor, 0o600)
        with os.fdopen(descriptor, "w", encoding="utf-8", newline="") as output:
            output.write(text)
            output.flush()
            os.fsync(output.fileno())
    except BaseException:
        destination.unlink()
        raise


def main(argv=None):
    parser = argparse.ArgumentParser(description=__doc__)
    commands = parser.add_subparsers(dest="mode", required=True)
    for mode in ("env", "agents", "inspect"):
        command = commands.add_parser(mode)
        command.add_argument("--input", required=True)
        if mode != "inspect":
            command.add_argument("--apply", action="store_true")
            command.add_argument("--output")
        if mode == "env":
            command.add_argument("--source-prefix", required=True)
            command.add_argument("--target-prefix", default="GAMELIB")
            command.add_argument("--drop-key", action="append", default=[])
        else:
            command.add_argument("--" + ("terms" if mode == "inspect" else "manifest"), required=True)
    args = parser.parse_args(argv)
    try:
        if args.mode == "inspect":
            preview = inspect_agents(args)
        else:
            if args.apply and not args.output:
                raise ValueError("--apply requires --output")
            text, preview = (migrate_env if args.mode == "env" else migrate_agents)(args)
            if args.apply:
                write_new(args.output, args.input, text)
        print(json.dumps({"mode": args.mode, "applied": bool(getattr(args, "apply", False)),
                          "changes": preview}, ensure_ascii=False))
    except (ValueError, OSError, TypeError) as error:
        # Do not include source lines, prompt text, replacements or secret values.
        print("Migration refused: " + (str(error) if isinstance(error, ValueError)
                                      else type(error).__name__), file=sys.stderr)
        return 2
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
