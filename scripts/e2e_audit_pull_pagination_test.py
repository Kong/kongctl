import json
import unittest

from e2e_audit_pull_pagination import verify


def response(records, next_value=None, cursor="", *, nested=False):
    query = "map[filter[ts][gte]:start filter[ts][lte]:end filter[type]:authorization page[size]:1"
    if cursor:
        query += f" page[after]:{cursor}"
    query += "]"
    meta = {"page": {"next": next_value}} if nested else {"next": next_value}
    body = {"data": records, "meta": meta}
    return ("log_type=http_response method=GET route=/v3/audit-logs status_code=200 "
            f"query_params={json.dumps(query)} response_body={json.dumps(json.dumps(body))}")


def event(number):
    return {"id": str(number), "type": "authorization"}


def envelope(records, truncated=False):
    return {"data": records, "metadata": {"count": len(records), "truncated": truncated}}


class AuditPullPaginationTest(unittest.TestCase):
    def test_two_page_cursor_forms(self):
        for next_value, cursor in [
            ("opaque+cursor", "opaque+cursor"),
            ("/v3/audit-logs?page%5Bafter%5D=opaque+cursor", "opaque+cursor"),
            ("https://example.test/v3/audit-logs?page[after]=opaque%2Bcursor", "opaque+cursor"),
            ("/v3/audit-logs?page[after]=opaque%20cursor", "opaque cursor"),
        ]:
            for nested in (False, True):
                with self.subTest(next_value=next_value, nested=nested):
                    trace = "\n".join([response([event(1)], next_value, nested=nested),
                                       response([event(2)], cursor=cursor)])
                    result = verify(trace, envelope([event(1), event(2)]))
                    self.assertEqual(result["pages"], 2)

    def test_empty_stream_without_next_page(self):
        self.assertEqual(verify(response([]), envelope([]))["records"], 0)

    def test_early_stop_with_advertised_next_page_is_rejected(self):
        with self.assertRaisesRegex(AssertionError, "unconsumed next page"):
            verify(response([event(1)], "cursor"), envelope([event(1)]))

    def test_wrong_cursor_is_rejected(self):
        trace = "\n".join([response([event(1)], "correct+cursor"),
                           response([event(2)], cursor="wrong-cursor")])
        with self.assertRaisesRegex(AssertionError, "cursor was not consumed"):
            verify(trace, envelope([event(1), event(2)]))

    def test_filters_cannot_change_between_pages(self):
        for original, changed in [("lte]:end", "lte]:later"),
                                  ("type]:authorization", "type]:authentication"), ("page[size]:1", "page[size]:2")]:
            trace = "\n".join([response([event(1)], "cursor"),
                               response([event(2)], cursor="cursor").replace(original, changed)])
            with self.subTest(changed=changed), self.assertRaises(AssertionError):
                verify(trace, envelope([event(1), event(2)]))

    def test_limit_and_truncation_match_observed_pages(self):
        trace = "\n".join(response([event(n)], f"cursor-{n}", f"cursor-{n-1}" if n > 1 else "")
                          for n in range(1, 6))
        rows = [event(n) for n in range(1, 6)]
        self.assertEqual(verify(trace, envelope(rows, True))["records"], 5)
        with self.assertRaisesRegex(AssertionError, "truncation"):
            verify(trace, envelope(rows, False))

    def test_extra_page_or_wrong_output_order_is_rejected(self):
        trace = "\n".join([response([event(1)], "cursor"), response([event(2)], cursor="cursor")])
        with self.assertRaisesRegex(AssertionError, "records or order"):
            verify(trace, envelope([event(2), event(1)]))
        with self.assertRaisesRegex(AssertionError, "after reaching its limit"):
            verify(trace, envelope([event(1)]), limit=1)

    def test_non_successful_http_attempt_does_not_count_as_a_page(self):
        denied = "log_type=http_response method=GET route=/v3/audit-logs status_code=401"
        result = verify(denied + "\n" + response([event(1)]), envelope([event(1)]))
        self.assertEqual(result["pages"], 1)

    def test_missing_or_partial_trace_is_rejected(self):
        for trace in ("", "log_type=http_response method=GET route=/v3/audit-logs status_code=200",
                      response([event(1)])[:-1]):
            with self.subTest(trace=trace), self.assertRaises((AssertionError, KeyError, ValueError)):
                verify(trace, envelope([event(1)]))


if __name__ == "__main__":
    unittest.main()
