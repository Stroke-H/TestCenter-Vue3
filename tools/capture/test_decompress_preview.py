"""Tests for bounded HTTP preview decompression helper."""
import unittest
import brotli
from decompress_preview import MAX_OUTPUT, decompress_brotli


class DecompressPreviewTests(unittest.TestCase):
    def test_brotli_roundtrip_and_bomb_limit(self):
        sample = b'{"code":0,"message":"ok","drama":"E16"}'
        out, truncated = decompress_brotli(brotli.compress(sample))
        self.assertFalse(truncated)
        self.assertEqual(out, sample)

        bomb = brotli.compress(b"A" * (MAX_OUTPUT + 4096))
        out, truncated = decompress_brotli(bomb, limit=MAX_OUTPUT)
        self.assertTrue(truncated)
        self.assertEqual(len(out), MAX_OUTPUT)

        with self.assertRaises(Exception):
            decompress_brotli(b"not-valid-brotli-stream")


if __name__ == "__main__":
    unittest.main()
