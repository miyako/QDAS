"""Build qdas-cli with the installed Go toolchain and check its file contract."""
import json
import os
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile
import unittest

ROOT = Path(__file__).resolve().parents[1]
RESOURCES = ROOT / "tests/host/Resources"
sys.path[:0] = [str(ROOT / "scripts"), str(ROOT / "tests")]
from build_cli import smoke_test  # noqa: E402
from make_fixtures import CHARSETS, FIXTURES, encode  # noqa: E402


class NativeContractTests(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        selected = os.environ.get("TEST_CLI_LANGUAGE")
        if selected not in (None, "go"):
            raise unittest.SkipTest("TEST_CLI_LANGUAGE=" + selected)
        if shutil.which("go") is None:
            if selected:
                raise RuntimeError("selected go toolchain unavailable")
            raise unittest.SkipTest("go is not installed")
        scratch = tempfile.TemporaryDirectory(prefix="qdas 日本語 ' ")
        cls.addClassCleanup(scratch.cleanup)
        cls.scratch = Path(scratch.name)
        cls.executable = cls.scratch / ("qdas cli.exe" if os.name == "nt" else "qdas cli")
        environment = dict(os.environ, CGO_ENABLED="0", GOTOOLCHAIN="local", GOPROXY="off")
        environment.pop("GOOS", None)
        environment.pop("GOARCH", None)
        for command in (["go", "build", "-o", str(cls.executable), "."], ["go", "test", "."]):
            subprocess.run(command, cwd=ROOT / "cli", env=environment, check=True, timeout=600)

    def run_cli(self, *args, status=0):
        result = subprocess.run([str(self.executable), *map(str, args)], capture_output=True, timeout=20)
        self.assertEqual(result.returncode, status, result)
        stream, other = (result.stderr, result.stdout) if status else (result.stdout, result.stderr)
        self.assertEqual(other, b"")
        self.assertTrue(stream.endswith(b"\n") and stream.count(b"\n") == 1)
        return json.loads(stream)

    def folder(self):
        return Path(tempfile.mkdtemp(dir=self.scratch))

    def document(self, folder, value):
        path = folder / "document.json"
        path.write_text(json.dumps(value, ensure_ascii=False), encoding="utf-8")
        return path

    def test_contract_vectors(self):
        version = json.loads((ROOT / "template.json").read_text())["version"]
        smoke_test(self.executable, version, ROOT / "tests/cli-contract.json")

    def test_version(self):
        result = subprocess.run([str(self.executable), "--version"], capture_output=True, timeout=20)
        self.assertEqual(result.stdout, b'{"protocol":1,"version":"21.0.2"}\n')

    def test_fixtures_match_their_generator(self):
        for name, text in FIXTURES.items():
            self.assertEqual((RESOURCES / name).read_bytes(), encode(text, CHARSETS.get(name, "cp1252")), name)

    def test_host_contract_cases_are_real_output(self):
        cases = json.loads((ROOT / "tests/host/contract.json").read_text(encoding="utf-8"))["feature"]["cases"]
        commands = [["read", "--input", RESOURCES / "lines.dfq"], ["read", "--input", RESOURCES / "fields.dfq"],
                    ["read", "--input", RESOURCES / "split.dfd", "--values", RESOURCES / "split.dfx"],
                    ["inspect", "--input", RESOURCES / "fields.dfq"], ["capabilities"]]
        self.assertEqual(len(cases), len(commands))
        for case, command in zip(cases, commands):
            self.assertEqual(self.run_cli(*command), case["value"])
            self.assertEqual(json.loads(case["stdout"]), case["value"])

    def test_round_trips_every_layout_and_encoding(self):
        original = self.run_cli("read", "--input", RESOURCES / "lines.dfq")["document"]
        for layout in ("fields", "lines"):
            for encoding in ("auto", "windows-1252", "utf-8", "utf-16le", "utf-16be"):
                with self.subTest(layout=layout, encoding=encoding):
                    folder = self.folder()
                    source = self.document(folder, original)
                    self.run_cli("write", "--document", source, "--output", folder / "a.dfq",
                                 "--layout", layout, "--encoding", encoding)
                    self.run_cli("write", "--document", source, "--output", folder / "b.dfd", "--values",
                                 folder / "b.dfx", "--layout", layout, "--encoding", encoding)
                    self.assertEqual(self.run_cli("read", "--input", folder / "a.dfq")["document"], original)
                    self.assertEqual(self.run_cli("read", "--input", folder / "b.dfd", "--values",
                                                  folder / "b.dfx")["document"], original)
                    self.assertEqual(sorted(p.name for p in folder.iterdir()),
                                     ["a.dfq", "b.dfd", "b.dfx", "document.json"])

    def test_dates_and_empty_positions(self):
        # What 4D hands over after CONVERT TO TEXT.
        source = self.folder() / "input"
        source.write_bytes(encode(FIXTURES["shift_jis.dfq"], "utf-8"))
        read = ["read", "--input", source, "--encoding", "utf-8"]
        result = self.run_cli(*read)
        self.assertEqual([d["code"] for d in result["diagnostics"]], ["empty_position"])
        self.assertEqual(result["document"]["characteristics"][0]["fields"]["K2002"], "表面の直径")
        rows = result["document"]["characteristics"][0]["measurements"]
        self.assertEqual([(r["dateTime"], r["K0006"]) for r in rows], [("2026-03-04T14:12:35", "B1")] * 2)
        rows = self.run_cli(*read, "--date-order", "dmy", "--empty-position", "clear")
        rows = rows["document"]["characteristics"][0]["measurements"]
        self.assertEqual(rows[0]["dateTime"], "2026-04-03T14:12:35")
        self.assertFalse({"K0004", "dateTime", "K0006"} & set(rows[1]))
        self.run_cli(*read, "--date-order", "ydm", status=2)
        self.run_cli(*read, "--empty-position", "x", status=2)

    def test_write_date_order(self):
        document = self.run_cli("read", "--input", RESOURCES / "lines.dfq")["document"]
        for order, expected in (("auto", b"12.03.2026/14:12:35"), ("mdy", b"03/12/2026/14:12:35"),
                                ("ymd", b"2026-03-12/14:12:35")):
            folder = self.folder()
            self.run_cli("write", "--document", self.document(folder, document), "--output", folder / "a.dfq",
                         "--date-order", order)
            self.assertIn(b"K0004/1 " + expected + b"\r\n", (folder / "a.dfq").read_bytes())
            again = self.run_cli("read", "--input", folder / "a.dfq")["document"]
            for a, b in zip(document["characteristics"][0]["measurements"], again["characteristics"][0]["measurements"]):
                self.assertEqual(a["dateTime"], b["dateTime"])

    def test_place(self):
        folder = self.folder()
        (folder / "a").write_bytes(b"\x83\x5c")
        (folder / "b").write_bytes(b"values")
        place = ["place", "--source", folder / "a", "--output", folder / "x.dfd",
                 "--values-source", folder / "b", "--values", folder / "x.dfx"]
        self.assertEqual(self.run_cli(*place)["bytes"], 8)
        self.assertEqual((folder / "x.dfd").read_bytes(), b"\x83\x5c")
        self.assertEqual((folder / "x.dfx").read_bytes(), b"values")
        self.assertEqual(self.run_cli(*place, status=3)["error"]["code"], "output_exists")
        self.run_cli(*place, "--overwrite")
        self.run_cli(*place[:5], status=2)

    def test_output_is_protected(self):
        folder = self.folder()
        source = self.document(folder, self.run_cli("read", "--input", RESOURCES / "lines.dfq")["document"])
        output = folder / "out.dfq"
        output.write_bytes(b"keep")
        write = ["write", "--document", source, "--output", output]
        self.assertEqual(self.run_cli(*write, status=3)["error"]["code"], "output_exists")
        self.assertEqual(output.read_bytes(), b"keep")
        self.run_cli(*write, "--overwrite")
        self.assertIn(b"K0100 2\r\n", output.read_bytes())
        # An existing .dfx must stop the pair before the .dfd appears.
        (folder / "p.dfx").write_bytes(b"keep")
        self.run_cli("write", "--document", source, "--output", folder / "p.dfd", "--values", folder / "p.dfx", status=3)
        self.assertFalse((folder / "p.dfd").exists())

    def test_failures_name_the_cause(self):
        error = self.run_cli("read", "--input", RESOURCES / "malformed.dfq", status=4)["error"]
        self.assertEqual((error["code"], error["line"], error["source"]), ("malformed", 14, "input"))
        self.assertEqual(self.run_cli("read", "--input", self.scratch / "none.dfq", status=3)["error"]["code"], "io")
        self.assertEqual(self.run_cli("read", "--input", RESOURCES / "lines.dfq", "--max-input-bytes", "10",
                                      status=6)["error"]["code"], "resource_limit")
        folder = self.folder()
        source = self.document(folder, {"parts": [{"fields": {"K1001": "P", "K1002": "軸受"}}], "characteristics": [
            {"fields": {"K2001": "1", "K2002": "直径"}, "measurements": []}]})
        self.assertEqual(self.run_cli("write", "--document", source, "--output", folder / "x.dfq", "--encoding",
                                      "windows-1252", status=7)["error"]["code"], "encoding")
        self.assertFalse((folder / "x.dfq").exists())
        for arguments in (["--output", folder / "x.txt"], ["--output", folder / "x.dfd"],
                          ["--output", folder / "x.dfd", "--values", folder / "y.dfx"],
                          ["--output", folder / "x.dfq", "--overwrite", "--overwrite"]):
            self.run_cli("write", "--document", source, *arguments, status=2)


if __name__ == "__main__":
    unittest.main()
