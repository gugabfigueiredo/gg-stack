#!/usr/bin/env bash
set -euo pipefail

exec "$(dirname "$0")/plan.sh" --self-test
