import importlib.util
import tempfile
import unittest
from pathlib import Path
from mitmproxy import connection, http, io, tcp
from mitmproxy.io import tnetstring

spec = importlib.util.spec_from_file_location("verify_archive", Path(__file__).with_name("verify_archive.py"))
module = importlib.util.module_from_spec(spec)
spec.loader.exec_module(module)

class ArchiveChecks(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        self.path = Path(self.temp.name, "native.mitm")

    def fixture(self):
        client = connection.Client(peername=("127.0.0.1", 12345), sockname=("127.0.0.1", 18080))
        server = connection.Server(address=("example.test", 443))
        item = http.HTTPFlow(client, server)
        item.request = http.Request.make("POST", "https://example.test/?token=SECRET", b"x" * 70000)
        item.request.headers.add("Authorization", "SECRET")
        item.response = http.Response.make(200, b"{}")
        return item, tcp.TCPFlow(client, server)

    def test_http_tcp_counts_without_traffic_output(self):
        with self.path.open("wb") as out:
            writer = io.FlowWriter(out)
            for item in self.fixture():
                writer.add(item)
        value = module.verify(self.path)
        self.assertEqual(value, {"records": 2, "protocols": {"http": 1, "tcp": 1}, "missing_bodies": 0})
        self.assertNotIn("SECRET", str(value))

    def test_truncated_tail_is_not_normal_eof(self):
        with self.path.open("wb") as out:
            io.FlowWriter(out).add(self.fixture()[0])
            out.write(b"100:truncated")
        with self.assertRaises(ValueError):
            module.verify(self.path)

    def test_declared_huge_record_rejected_before_allocation(self):
        self.path.write_bytes(b"999999999:")
        with self.assertRaisesRegex(ValueError, "record budget"):
            module.verify(self.path)

    def test_newer_archive_format_is_rejected_without_modifying_source(self):
        state = self.fixture()[0].get_state()
        state["version"] = 999999
        raw = tnetstring.dumps(state)
        self.path.write_bytes(raw)
        with self.assertRaises(ValueError):
            module.verify(self.path)
        self.assertEqual(self.path.read_bytes(), raw)

    def test_missing_response_and_empty_archive_are_explicit(self):
        item = self.fixture()[0]
        item.request.raw_content = None
        item.response = None
        with self.path.open("wb") as out:
            io.FlowWriter(out).add(item)
        self.assertEqual(module.verify(self.path)["missing_bodies"], 2)
        self.path.write_bytes(b"")
        self.assertEqual(module.verify(self.path)["records"], 0)

if __name__ == "__main__":
    unittest.main()
