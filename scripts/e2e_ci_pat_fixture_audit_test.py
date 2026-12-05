"""The read-only fixture audit must match recorded identity without printing secrets."""
import contextlib
import io
import json
import unittest
from unittest.mock import patch

import e2e_ci_pat_fixture_audit as audit


class AuditTests(unittest.TestCase):
    def run_audit(self, changes=None, status=200):
        user = "11111111-2222-4333-8444-555555555555"
        token = {**audit.EXPECTED, "secret": "never-print-this", **(changes or {})}
        output = io.StringIO()
        with patch.object(audit, "get", side_effect=[(200, {"id": user}), (status, token)]) as get:
            with contextlib.redirect_stdout(output):
                audit.main()
        self.assertEqual([("/v3/users/me",), (f"/v3/users/{user}/access-tokens/{audit.EXPECTED['id']}",)],
                         [call.args for call in get.call_args_list])
        self.assertNotIn("never-print-this", output.getvalue())
        return json.loads(output.getvalue())

    def test_records_safe_metadata_at_creation_artifact_precision(self):
        result = self.run_audit({"expires_at": "2026-12-06T00:10:33.123456Z"})
        self.assertTrue(result["fixture_present"])
        self.assertEqual(0, result["writes"])

    def test_refuses_wrong_identity_or_expiration(self):
        for changed in ({"id": "different"}, {"name": "other-token"},
                        {"expires_at": "2026-12-06T00:10:34Z"}):
            with self.subTest(changed=changed), self.assertRaises(AssertionError):
                self.run_audit(changed)

    def test_absent_token_needs_no_action(self):
        self.assertFalse(self.run_audit(status=404)["fixture_present"])


if __name__ == "__main__":
    unittest.main()
