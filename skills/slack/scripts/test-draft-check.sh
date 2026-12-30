#!/usr/bin/env bash
set -uo pipefail
H="$(dirname "$0")/draft-check.sh"; fail=0
check() { local got; got=$(printf '%s' "$2" | "$H"); w=false; [[ -z "$got" ]] || w=true; if [[ "$w" == "$1" ]]; then echo "ok   $3"; else echo "FAIL $3"; fail=1; fi; }
check false '{"tool_response":{"draft_id":"Dr0CB32L97U3","message":"Draft created"}}' "saved draft is quiet"
check false '{"tool_response":[{"type":"text","text":"{\"draft_id\":\"Dr0CB32L97U3\"}"}]}' "draft_id inside a text block is quiet"
check true  '{"tool_response":{"message":"Draft created"}}' "created without draft_id warns"
exit $fail
