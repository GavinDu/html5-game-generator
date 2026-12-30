#!/usr/bin/env python3
"""Compare the live app's games with the saved ones around a republish.

A published Replit app starts each publish on a fresh disk. Run this before a
publish, and stop when it fails; run it again after, with the file it wrote.
It only reads public pages, signed out, and changes nothing.

  check.py before --live https://app.example --saved telemetry/store-state.json --out feed.json
  check.py after  --live https://app.example --was feed.json

Exit codes: 0 go on, 1 games would be or were lost, 2 could not check,
3 nothing public would be lost, but private games can't be seen from outside
(--accept-unseen turns this into 0, once the owner of the app said yes).
"""
import argparse
import json
import sys
import urllib.error
import urllib.parse
import urllib.request


def get(live, path):
    with urllib.request.urlopen(live.rstrip("/") + path, timeout=30) as res:
        return json.load(res)


def feed(live):
    ids, cursor = set(), None
    for _ in range(500):
        query = {"scope": "for_you"}
        if cursor:
            query["cursor"] = cursor
        page = get(live, "/v1/feed?" + urllib.parse.urlencode(query))
        ids.update(card["game_id"] for card in page.get("cards") or [])
        cursor = page.get("next_cursor")
        if not cursor:
            return ids
    raise ValueError("the feed never ended")


def before(args):
    ids = feed(args.live)
    if args.out:
        with open(args.out, "w") as f:
            json.dump(sorted(ids), f)
    print("The live app shows %d games: %s" % (len(ids), ", ".join(sorted(ids))))
    if get(args.live, "/readyz").get("games_survive_republish") is True:
        print("OK: the live app keeps its games in the database, so a publish leaves them there.")
        return 0
    print("The live app keeps its games in a file that a publish replaces.")
    if not args.saved:
        print("STOP: name the file that gets published with --saved.")
        return 2
    with open(args.saved) as f:
        saved = set(json.load(f)["games"])
    missing = ids - saved
    if missing:
        print("STOP: a publish would remove %d of them: %s" % (len(missing), ", ".join(sorted(missing))))
        return 1
    print("Every public game is in the file. Private games made on the live app can't be seen from here, and a publish would remove them.")
    return 0 if args.accept_unseen else 3


def after(args):
    with open(args.was) as f:
        was = set(json.load(f))
    ids = feed(args.live)
    missing = was - ids
    if missing:
        print("LOST: %d games are no longer there: %s" % (len(missing), ", ".join(sorted(missing))))
        return 1
    print("OK: all %d games are still there (%d now)." % (len(was), len(ids)))
    if get(args.live, "/readyz").get("games_survive_republish") is not True:
        print("BUT: the live app still keeps its games in a file. The next publish removes what is made from now on (docs/LIVE_DATA.md).")
        return 1
    print("OK: the live app keeps its games in the database.")
    return 0


def main():
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    sub = parser.add_subparsers(dest="when", required=True)
    b = sub.add_parser("before")
    b.add_argument("--live", required=True)
    b.add_argument("--saved")
    b.add_argument("--out")
    b.add_argument("--accept-unseen", action="store_true")
    b.set_defaults(run=before)
    a = sub.add_parser("after")
    a.add_argument("--live", required=True)
    a.add_argument("--was", required=True)
    a.set_defaults(run=after)
    args = parser.parse_args()
    try:
        return args.run(args)
    except (OSError, ValueError, KeyError, urllib.error.URLError) as err:
        print("STOP: could not check: %s" % err)
        return 2


if __name__ == "__main__":
    sys.exit(main())
