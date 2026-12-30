#!/usr/bin/env python3
"""Tests of noname.py (#936): the session order and the marks. Every expected value is by hand."""
import contextlib, io, json, pathlib, sys, tempfile, unittest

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

    def test_one_arms_words_do_not_speak_for_both(self):
        repo = next(iter(noname.SET["pins"]))
        with tempfile.TemporaryDirectory() as d:
            root = pathlib.Path(d) / "corpora/sem"
            (root / repo / "pkg").mkdir(parents=True)
            (root / repo / "pkg/a.go").write_text("package a\n\nfunc Load() {}\n\nfunc Save() {}\n")

            def page(order):
                runs = pathlib.Path(d) / "".join(order)
                for name, arm in zip("ab", order):   # grade.py reads the folders by name, so the last one's words would win
                    why, line = {"t0": ("found by code_search", 3), "base": ("gopls shows it", 40)}[arm]
                    items = [{"kind": "code", "repository": repo, "path": "pkg/a.go", "symbol": "Load", "line": line, "why": why},
                             {"kind": "code", "repository": repo, "path": "pkg/a.go", "symbol": "Save", "line": 5, "why": "same"}]
                    (runs / name).mkdir(parents=True)
                    (runs / name / "N01-p1.json").write_text(json.dumps({"id": "N01", "corpus": "sem", "arm": arm, "pass": 1, "status": "answered",
                                                                        "answer": {"complete": False, "items": items}, "bytes": 1, "calls": 1, "cost_usd": 1}))
                argv = [str(runs), "--corpora", str(root.parent)]
                noname.main_of(noname.grade, argv)
                with contextlib.redirect_stdout(io.StringIO()):
                    noname.judge_page(argv)
                return json.loads((runs / "outside.json").read_text()), (runs / "to-judge.md").read_text()

            got, text = page(("t0", "base"))
            self.assertEqual((got, text), page(("base", "t0")), "the page is the same whichever arm comes last")
            load, save = got[f"N01|code|{repo}|pkg/a.go|Load|"], got[f"N01|code|{repo}|pkg/a.go|Save|"]
            self.assertEqual((load["why"], load["not_in_corpus"], "line" in load["item"]), ("[tool] shows it | found by [tool]", None, False))
            self.assertEqual((save["why"], save["item"]["line"]), ("same", 5))
            self.assertIn("Said: [tool] shows it | found by [tool]\n", text)
            self.assertIn("3: func Load() {}", text)


if __name__ == "__main__":
    unittest.main()
