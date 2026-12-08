#!/usr/bin/env python3
"""Run with python3 -m unittest discover -s scripts -p test_migrate_gamelib_config.py."""
import hashlib
import json
from pathlib import Path
import shutil
import sqlite3
import stat
import subprocess
import sys
import tempfile
import unittest

TOOL = Path(__file__).with_name("migrate_gamelib_config.py")


def sha(text):
    return hashlib.sha256(text.encode()).hexdigest()


class ConfigMigrationTest(unittest.TestCase):
    def setUp(self):
        self.directory = tempfile.TemporaryDirectory()
        self.addCleanup(self.directory.cleanup)
        self.root = Path(self.directory.name)

    def save(self, name, data):
        path = self.root / name
        path.write_text(json.dumps(data, ensure_ascii=False), encoding="utf-8")
        return path

    def run_tool(self, mode, *arguments, ok=True):
        result = subprocess.run([sys.executable, str(TOOL), mode, *map(str, arguments)],
                                capture_output=True, text=True)
        self.assertEqual(result.returncode, 0 if ok else 2, result.stderr)
        self.assertNotIn("sensitive-value-do-not-print", result.stdout + result.stderr)
        self.assertNotIn("PriorProduct secret prompt", result.stdout + result.stderr)
        return result

    def test_env_preview_apply_permissions_and_repeat(self):
        source = self.root / "before.env"
        original = ('# config\r\nexport PRIOR_API_KEY = "sensitive-value-do-not-print"\r\n'
                    "UNCHANGED=keep\r\nPRIOR_MULTILINE='first\r\nPRIOR_IN_QUOTE=untouched\r\nlast'\r\n"
                    'RETIRED_PACKAGE=remove-me\r\n')
        source.write_bytes(original.encode())
        output = self.root / "after.env"
        arguments = ("--input", source, "--source-prefix", "PRIOR", "--drop-key", "RETIRED_PACKAGE")
        preview = self.run_tool("env", *arguments, "--output", output)
        self.assertFalse(output.exists())
        self.assertEqual(self.run_tool("env", *arguments).stdout, preview.stdout)
        self.run_tool("env", *arguments, "--apply", "--output", output)
        expected = original.replace("PRIOR_API_KEY", "GAMELIB_API_KEY").replace(
            "PRIOR_MULTILINE", "GAMELIB_MULTILINE").replace("RETIRED_PACKAGE=remove-me\r\n", "")
        self.assertEqual(output.read_bytes(), expected.encode())
        self.assertEqual(source.read_bytes(), original.encode())
        self.assertEqual(stat.S_IMODE(output.stat().st_mode), 0o600)
        self.run_tool("env", *arguments, "--apply", "--output", output, ok=False)
        self.run_tool("env", *arguments, "--apply", "--output", source, ok=False)
        self.assertEqual(output.read_bytes(), expected.encode())

    def test_env_conflicts_duplicates_missing_output_and_symlink(self):
        source = self.root / "before.env"
        source.write_text("PRIOR_KEY=one\nGAMELIB_KEY=two\n")
        output = self.root / "after.env"
        args = ("--input", source, "--source-prefix", "PRIOR", "--apply", "--output", output)
        self.run_tool("env", *args, ok=False)
        self.assertFalse(output.exists())
        source.write_text("PRIOR_KEY=one\nPRIOR_KEY=two\n")
        self.run_tool("env", *args, ok=False)
        source.write_text("PRIOR_KEY=one\n")
        self.run_tool("env", "--input", source, "--source-prefix", "PRIOR", "--apply", ok=False)
        output.symlink_to(source)
        self.run_tool("env", *args, ok=False)
        self.assertEqual(source.read_text(), "PRIOR_KEY=one\n")

    def test_env_rejects_references_to_renamed_or_dropped_keys(self):
        source, output = self.root / "references.env", self.root / "references.after.env"
        for expression in ('"${PRIOR_ROOT}/files"', '"$PRIOR_ROOT/files"',
                           '"${PRIOR_ROOT:-/fallback}/files"', '"${#PRIOR_ROOT}"',
                           "'${PRIOR_ROOT}/literal'", '"${RETIRED_KEY}/files"'):
            with self.subTest(expression=expression):
                original = "PRIOR_ROOT=/srv/example\nPRIOR_STORAGE_DIR=" + expression + "\nRETIRED_KEY=value\n"
                source.write_text(original)
                result = self.run_tool("env", "--input", source, "--source-prefix", "PRIOR",
                                       "--drop-key", "RETIRED_KEY", "--apply", "--output", output, ok=False)
                self.assertIn("references", result.stderr)
                self.assertFalse(output.exists())
                self.assertEqual(source.read_text(), original)
                self.assertNotIn("/srv/example", result.stdout + result.stderr)
        source.write_text('PRIOR_ROOT=/srv/example\nUNCHANGED="${OTHER_ROOT}/files"\n')
        self.run_tool("env", "--input", source, "--source-prefix", "PRIOR", "--apply", "--output", output)
        self.assertIn('${OTHER_ROOT}/files', output.read_text())

    def agent_fixture(self):
        return [{"id": "agent-1", "tenant_id": 7, "config": {
            "system_prompt": "PriorProduct secret prompt",
            "system_prompt_id": "builtin-agent-system",
            "context_template": "PriorProduct context", "context_template_id": "builtin-qa-context",
            "rewrite_prompt_system": "PriorProduct rewrite", "rewrite_prompt_user": "{query}",
            "fallback_prompt": "PriorProduct fallback", "fallback_response": "PriorProduct fixed",
            "intent_prompts": {"chat": "PriorProduct chat", "other": "keep intent"},
            "question_suggestions": {"follow_ups": {"additional_instruction": "PriorProduct follow-up", "count": 3}},
            "model_id": "existing-model", "allowed_tools": ["knowledge_search"],
            "summary": "PriorProduct summary", "unrelated": {"system_prompt": "PriorProduct untouched"},
        }}, {"id": "agent-1", "tenant_id": 8, "config": {"system_prompt": "other tenant"}}]

    def manifest(self, data, path="system_prompt", after="Gamelib assistant"):
        value = data[0]["config"]
        for part in path.split("."):
            value = value[part]
        return [{"id": "agent-1", "tenant_id": 7, "path": path, "before_sha256": sha(value), "after": after}]

    def test_sqlite_copy_export_patch_reimport_preserves_business_data(self):
        live_path, copy_path = self.root / "live.db", self.root / "copy.db"
        with sqlite3.connect(live_path) as live:
            live.executescript('CREATE TABLE custom_agents(id TEXT, tenant_id INTEGER, config TEXT, PRIMARY KEY(id, tenant_id));'
                               'CREATE TABLE documents(id TEXT, content TEXT);'
                               'CREATE TABLE messages(id TEXT, content TEXT, summary TEXT);')
            for row in self.agent_fixture():
                live.execute("INSERT INTO custom_agents VALUES(?,?,?)", (row["id"], row["tenant_id"], json.dumps(row["config"])))
            live.execute("INSERT INTO documents VALUES(?,?)", ("doc-1", "PriorProduct document"))
            live.execute("INSERT INTO messages VALUES(?,?,?)", ("msg-1", "PriorProduct history", "PriorProduct compressed summary"))
        shutil.copy2(live_path, copy_path)
        with sqlite3.connect(copy_path) as clone:
            data = [{"id": row[0], "tenant_id": row[1], "config": json.loads(row[2])}
                    for row in clone.execute("SELECT id,tenant_id,config FROM custom_agents ORDER BY tenant_id")]
            before_docs = clone.execute("SELECT * FROM documents").fetchall()
            before_messages = clone.execute("SELECT * FROM messages").fetchall()
            export = self.save("agents.json", data)
            patches = self.manifest(data) + self.manifest(data, "context_template", "") + self.manifest(data, "intent_prompts.chat", "Gamelib chat")
            patches += self.manifest(data, "question_suggestions.follow_ups.additional_instruction", "Gamelib follow-up")
            manifest = self.save("patches.json", patches)
            output = self.root / "agents.after.json"
            args = ("--input", export, "--manifest", manifest)
            self.run_tool("agents", *args)
            self.assertFalse(output.exists())
            self.run_tool("agents", *args, "--apply", "--output", output)
            result = json.loads(output.read_text())
            for row in result:
                clone.execute("UPDATE custom_agents SET config=? WHERE id=? AND tenant_id=?",
                              (json.dumps(row["config"]), row["id"], row["tenant_id"]))
            expected = self.agent_fixture()
            expected[0]["config"]["system_prompt"] = "Gamelib assistant"
            expected[0]["config"]["context_template"] = ""
            expected[0]["config"]["intent_prompts"]["chat"] = "Gamelib chat"
            expected[0]["config"]["question_suggestions"]["follow_ups"]["additional_instruction"] = "Gamelib follow-up"
            self.assertEqual(result, expected)
            self.assertEqual(clone.execute("SELECT * FROM documents").fetchall(), before_docs)
            self.assertEqual(clone.execute("SELECT * FROM messages").fetchall(), before_messages)
            self.assertEqual(json.loads(export.read_text()), data)
            self.assertEqual(stat.S_IMODE(output.stat().st_mode), 0o600)
            reloaded = [json.loads(row[0]) for row in clone.execute("SELECT config FROM custom_agents ORDER BY tenant_id")]
            self.assertEqual(reloaded, [row["config"] for row in expected])
        with sqlite3.connect(live_path) as live:
            self.assertEqual(json.loads(live.execute("SELECT config FROM custom_agents WHERE tenant_id=7").fetchone()[0]), data[0]["config"])
        self.run_tool("agents", *args, "--apply", "--output", output, ok=False)
        self.run_tool("agents", "--input", output, "--manifest", manifest, ok=False)

    def test_agents_hash_allowlist_and_duplicate_rejection(self):
        data = self.agent_fixture()
        export = self.save("agents.json", data)
        good = self.manifest(data)
        for name, patches in {
            "stale": [dict(good[0], before_sha256="0" * 64)],
            "duplicate": good * 2,
            "template-id": [dict(good[0], path="system_prompt_id")],
            "summary": [dict(good[0], path="summary")],
            "nested": [dict(good[0], path="unrelated.system_prompt")],
            "missing": [dict(good[0], tenant_id=999)],
            "wrong-type": [dict(good[0], after={})],
        }.items():
            with self.subTest(name=name):
                manifest = self.save(name + ".json", patches)
                output = self.root / (name + ".after.json")
                self.run_tool("agents", "--input", export, "--manifest", manifest, "--apply", "--output", output, ok=False)
                self.assertFalse(output.exists())
        duplicate = self.save("duplicate-export.json", data + data[:1])
        self.run_tool("agents", "--input", duplicate, "--manifest", self.save("good.json", good), ok=False)

    def test_all_top_level_prompt_fields_can_be_patched(self):
        data = self.agent_fixture()
        paths = ("system_prompt", "context_template", "rewrite_prompt_system",
                 "rewrite_prompt_user", "fallback_prompt", "fallback_response")
        patches = [self.manifest(data, path, "Gamelib {query}")[0] for path in paths]
        export = self.save("all-prompts.json", data)
        manifest = self.save("all-prompts-manifest.json", patches)
        output = self.root / "all-prompts-after.json"
        self.run_tool("agents", "--input", export, "--manifest", manifest,
                      "--apply", "--output", output)
        result = json.loads(output.read_text())
        for path in paths:
            self.assertEqual(result[0]["config"][path], "Gamelib {query}")
        for field in ("system_prompt_id", "context_template_id", "allowed_tools", "model_id"):
            self.assertEqual(result[0]["config"][field], data[0]["config"][field])

    def test_inspect_only_reports_allowed_field_hashes(self):
        data = self.agent_fixture()
        export = self.save("agents.json", data)
        terms = self.save("terms.json", ["priorproduct"])
        preview = json.loads(self.run_tool("inspect", "--input", export, "--terms", terms).stdout)
        found = {item["path"] for item in preview["changes"]}
        self.assertIn("system_prompt", found)
        self.assertIn("intent_prompts.chat", found)
        self.assertIn("question_suggestions.follow_ups.additional_instruction", found)
        self.assertNotIn("summary", found)
        self.assertNotIn("unrelated.system_prompt", found)
        for item in preview["changes"]:
            self.assertEqual(set(item), {"id", "tenant_id", "path", "before_sha256"})
        self.assertEqual(json.loads(export.read_text()), data)


if __name__ == "__main__":
    unittest.main()
