import re
import subprocess
import unittest
from pathlib import Path


DEPLOY = Path(__file__).resolve().parents[2] / "deploy"
PRIVATE = {
    "/cal/*",
    "/oauth/*",
    "/mcp",
    "/subscriptions/confirm",
    "/api/v1/me/drafts/*",
    "/api/v1/me/assistants/*",
}


class ProxyPrivacyTests(unittest.TestCase):
    def test_caddy_private_paths(self):
        # Site-specific patches can be private to a deployment checkout.
        # Check those present without requiring them in a fresh clone.
        for path in [DEPLOY / "shared/Caddyfile.example", *DEPLOY.glob("*/caddy.patch")]:
            with self.subTest(path=path.name):
                lines = path.read_text().splitlines()
                if path.suffix == ".patch":
                    subprocess.run(
                        ["git", "apply", "--numstat", str(path)],
                        cwd=DEPLOY.parent,
                        stdout=subprocess.DEVNULL,
                        check=True,
                    )
                    lines = [line[1:] for line in lines if line.startswith("+")]
                directives = [line.split() for line in lines]
                self.assertIn(["log_skip", "@private"], directives)
                paths = [d[2:] for d in directives if d[:2] == ["@private", "path"]]
                self.assertEqual(len(paths), 1)
                self.assertTrue(PRIVATE.issubset(paths[0]))

    def test_nginx_private_paths(self):
        config = (DEPLOY / "nginx.conf.example").read_text()
        block = re.search(r"location ~ (\S+) \{([^}]+)\}", config)
        self.assertIsNotNone(block)
        self.assertIn("access_log off;", block[2])
        self.assertIn("error_log /dev/null;", block[2])
        for pattern in PRIVATE:
            self.assertRegex(pattern.replace("*", "sample"), block[1])
        self.assertNotRegex("/games", block[1])
