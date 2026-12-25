# Control-plane apply replay

The scenario passed live recording and three strict, network-isolated replays
of all 25 exchanges. The recording ran under the acceptance-3 organization
lock with successful before and after resets.

Coverage includes create, description/label addition, label value changes,
label removal/addition, and preservation of the management namespace label.
The recording verifies explicit authentication and proxy URL values on
create, their update and readback, zero-change planning after the update,
a filtered dump round trip, and deletion.

The CREATE is exchange 2, and the authentication and proxy URL PATCH is
exchange 18. All exchanges use strict ordering.

Only eligible PRs replay this scenario. Main and force-live runs stay live.
Scenario input or assertion changes require a fresh recording in the same PR.

[Live recording](https://github.com/Kong/kongctl/actions/runs/51696764771/job/159810358013)
and [three isolated replays](https://github.com/Kong/kongctl/actions/runs/51696764771/job/159810706714).
