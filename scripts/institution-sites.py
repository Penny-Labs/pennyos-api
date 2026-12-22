"""Build the public website allowlist from a local copy of the name registry."""

import json
import re
import sys
import unicodedata
from collections import defaultdict
from urllib.parse import urlsplit


by_name = defaultdict(set)
for row in json.load(sys.stdin):
    name = row["display_name"]
    if name in {"Bank", "not applicable"}:
        continue
    # Match the UI's normalized directory keys. A missing website on one of
    # several same-named institutions makes that whole entry ambiguous.
    key = "".join(c for c in unicodedata.normalize("NFKD", name).lower() if c.isalnum())
    website = row["meta"].get("website") or ""
    url = urlsplit(website if "://" in website else "//" + website)
    by_name[key].add((url.hostname or "").rstrip("."))

for key, hosts in sorted(by_name.items()):
    if len(hosts) != 1 or not re.fullmatch("[a-z0-9]+", key):
        continue
    host = next(iter(hosts))
    if re.fullmatch(r"([a-z0-9-]+\.)+[a-z]{2,}", host):
        print(f"us-{key}\t{host}")
