#!/usr/bin/env python3
"""Tests of noname.py (#936): the session order and the marks. Every expected value is by hand."""
import json, pathlib, sys, tempfile, unittest

sys.path.insert(0, str(pathlib.Path(__file__).resolve().parent))
import noname  # noqa: E402


def rows(a, b, **change):
    """72 graded sessions, each arm's the same (found, false, bytes, price); change: "N01 t0 1" -> another."""
    out = []
    for q in noname.IDS:
        for arm, vals in (("t0", a), ("base", b)):
            for p in (1, 2, 3):
                found, false, size, price = change.get(f"{q}_{arm}_{p}", vals)
                out.append({"id": q, "arm": arm, "pass": p, "found": ["x"] * found, "false_items": ["x"] * false, "bytes": size, "cost_usd": price, "unjudged": 0})
    return out


class Marks(unittest.TestCase):
    def verdict(self, *a, **k):
        return noname.verdict(rows(*a, **k))["verdict"]

    def test_the_marks(self):
        b = (10, 2, 1000, 1.0)
        self.assertEqual(self.verdict((10, 2, 700, 0.7), b), "pass", "each mark met exactly")
        self.assertEqual(self.verdict((10, 2, 701, 0.7), b), "between")
        self.assertEqual(self.verdict((10, 2, 700, 0.71), b), "between")
        self.assertEqual(self.verdict((10, 3, 700, 0.7), b), "between", "3 is not more than 1.5 times 2")
        self.assertEqual(self.verdict((10, 4, 700, 0.7), b), "stop")
        self.assertEqual(self.verdict((10, 2, 700, 1.0), b), "stop", "the same price")
        self.assertEqual(self.verdict((9, 2, 700, 0.7), b), "between", "90% is not under 90%")
        self.assertEqual(self.verdict((8, 2, 700, 0.7), b), "stop")
        self.assertEqual(self.verdict((19, 2, 700, 0.7), (20, 2, 1000, 1.0)), "pass", "95% exactly")

    def test_a_shell_arm_without_false_items(self):
        b = (10, 0, 1000, 1.0)
        self.assertEqual(self.verdict((10, 0, 700, 0.7), b), "pass")
        one = {"N01_t0_1": (10, 1, 700, 0.7), "N01_t0_2": (10, 1, 700, 0.7)}
        self.assertEqual(self.verdict((10, 0, 700, 0.7), b, **one), "stop", "one question's median is 1, and 1 is more than 1.5 times 0")
        del one["N01_t0_2"]
        self.assertEqual(self.verdict((10, 0, 700, 0.7), b, **one), "pass", "a false item in one pass of three leaves the median at 0")

    def test_medians_by_question_then_summed(self):
        # A different question is dear in each pass: every pass totals 11 + 50, every median is 1.
        dear = {f"N0{p}_t0_{p}": (10, 0, 700, 50) for p in (1, 2, 3)}
        got = noname.verdict(rows((10, 0, 700, 1), (10, 0, 1000, 2), **dear))
        self.assertEqual((got["sums_of_medians"]["t0"]["price"], got["pass_totals"]["t0"]["price"]), (12, [61, 61, 61]))
        self.assertEqual(got["verdict"], "pass")

    def test_an_incomplete_run_has_no_verdict(self):
        full = rows((10, 0, 700, 0.7), (10, 0, 1000, 1.0))
        self.assertEqual(noname.verdict(full[1:])["missing"], [("N01", "t0", 1)])
        self.assertIn("incomplete", noname.verdict([dict(full[0], unjudged=1)] + full[1:])["verdict"])
        self.assertIn("incomplete", noname.verdict(full + full[:1])["verdict"])

    def test_the_order(self):
        got = noname.order()
        self.assertEqual(got[::2], [(1, 0, "t0"), (1, 1, "base"), (2, 0, "base"), (2, 1, "t0"), (3, 0, "t0"), (3, 1, "base")])
        self.assertTrue(all(x[:2] == y[:2] and x[2] != y[2] for x, y in zip(got[::2], got[1::2])), "both arms back to back")
        self.assertEqual((len(got), len(set(got))), (12, 12))
        self.assertEqual(sum(len(noname.BLOCKS[b]) for _, b, _ in got), 72)

    def test_a_lost_session_is_counted_before_a_restart(self):
        with tempfile.TemporaryDirectory() as d:
            d = pathlib.Path(d)
            (d / "sem-t0").mkdir()
            line = json.dumps({"run": "sem-t0/N01-p1", "cost_usd": 2.5}) + "\n"
            log, ledger = d / "sem-t0/N01-p1.jsonl", d / "ledger.jsonl"
            for n in (1, 2, 3):
                log.write_text("x")
                with self.assertRaisesRegex(SystemExit, "not in the ledger"):
                    noname.settle(d)
                self.assertTrue(log.exists())
                ledger.write_text(line * n)
                if n < 3:
                    noname.settle(d)
                    self.assertTrue((d / f"sem-t0/N01-p1.failed-{n}.jsonl").exists())
            with self.assertRaisesRegex(SystemExit, "three times"):
                noname.settle(d)
            log.write_text("x")
            ledger.write_text(line * 4)
            log.with_suffix(".json").write_text("{}")
            noname.settle(d)
            self.assertTrue(log.exists(), "a finished session's transcript stays")


if __name__ == "__main__":
    unittest.main()
