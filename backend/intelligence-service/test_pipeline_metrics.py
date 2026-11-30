import unittest

from pipeline_metrics import PipelineMetrics, _percentile


class TestPipelineMetrics(unittest.TestCase):
    def test_records_successes_failures_and_skips(self):
        m = PipelineMetrics()
        t = m.start()
        m.finish("tier1", t, ok=True)
        t = m.start()
        m.finish("tier1", t, ok=False, error="model not loaded")
        m.skip("tier2")

        snap = m.snapshot()
        tier1 = snap["tiers"]["tier1"]
        self.assertEqual(tier1["completed"], 1)
        self.assertEqual(tier1["failed"], 1)
        self.assertEqual(tier1["last_error"], "model not loaded")
        self.assertEqual(tier1["latency_ms"]["samples"], 1)
        self.assertEqual(snap["tiers"]["tier2"]["skipped"], 1)
        self.assertEqual(snap["in_flight"], 0)

    def test_in_flight_tracks_open_work(self):
        m = PipelineMetrics()
        t = m.start()
        self.assertEqual(m.snapshot()["in_flight"], 1)
        m.finish("persist", t)
        self.assertEqual(m.snapshot()["in_flight"], 0)

    def test_extra_fields_are_merged(self):
        self.assertEqual(PipelineMetrics().snapshot(model="en_core_web_sm")["model"], "en_core_web_sm")

    def test_percentile(self):
        self.assertIsNone(_percentile([], 0.5))
        self.assertEqual(_percentile([10, 20, 30, 40], 0.5), 25)
        self.assertEqual(_percentile([5], 0.95), 5)


if __name__ == "__main__":
    unittest.main()
