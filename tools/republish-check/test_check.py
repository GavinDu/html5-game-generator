"""Runs the check against a small stand-in for the live app."""
import http.server
import json
import os
import subprocess
import sys
import tempfile
import threading
import unittest

HERE = os.path.dirname(os.path.abspath(__file__))


class Live(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        if self.path.startswith("/readyz"):
            body = {"games_survive_republish": self.server.survive} if self.server.survive is not None else {}
        elif "cursor=2" in self.path:
            body = {"cards": [{"game_id": g} for g in self.server.games[1:]]}
        else:
            body = {"cards": [{"game_id": g} for g in self.server.games[:1]], "next_cursor": "2"}
        raw = json.dumps(body).encode()
        self.send_response(200)
        self.end_headers()
        self.wfile.write(raw)

    def log_message(self, *args):
        pass


class CheckTest(unittest.TestCase):
    def setUp(self):
        self.live = http.server.ThreadingHTTPServer(("127.0.0.1", 0), Live)
        self.live.games, self.live.survive = ["shipped", "made-live"], None
        threading.Thread(target=self.live.serve_forever, daemon=True).start()
        self.dir = tempfile.TemporaryDirectory()

    def tearDown(self):
        self.live.shutdown()
        self.live.server_close()
        self.dir.cleanup()

    def file(self, name, value):
        path = os.path.join(self.dir.name, name)
        with open(path, "w") as f:
            json.dump(value, f)
        return path

    def check(self, *args):
        address = "http://127.0.0.1:%d" % self.live.server_address[1]
        done = subprocess.run([sys.executable, os.path.join(HERE, "check.py"), args[0], "--live", address, *args[1:]],
                              capture_output=True, text=True)
        return done.returncode, done.stdout

    def test_stops_when_the_saved_file_lacks_a_live_game(self):
        code, said = self.check("before", "--saved", self.file("s.json", {"games": {"shipped": {}}}))
        self.assertEqual(code, 1)
        self.assertIn("made-live", said)

    def test_private_games_need_a_yes(self):
        saved = self.file("s.json", {"games": {"shipped": {}, "made-live": {}}})
        self.assertEqual(self.check("before", "--saved", saved)[0], 3)
        self.assertEqual(self.check("before", "--saved", saved, "--accept-unseen")[0], 0)

    def test_goes_on_when_the_database_keeps_them(self):
        self.live.survive = True
        out = os.path.join(self.dir.name, "feed.json")
        self.assertEqual(self.check("before", "--out", out)[0], 0)
        self.assertEqual(self.check("after", "--was", out)[0], 0)
        self.live.games = ["shipped"]
        self.assertEqual(self.check("after", "--was", out)[0], 1)

    def test_after_says_when_the_next_publish_would_lose_games(self):
        self.live.survive = False
        self.assertEqual(self.check("after", "--was", self.file("f.json", ["shipped"]))[0], 1)

    def test_stops_when_the_app_does_not_answer(self):
        self.live.shutdown()
        self.live.server_close()
        self.assertEqual(self.check("before")[0], 2)
        self.live = http.server.ThreadingHTTPServer(("127.0.0.1", 0), Live)
        threading.Thread(target=self.live.serve_forever, daemon=True).start()


if __name__ == "__main__":
    unittest.main()
