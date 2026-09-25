#!/usr/bin/env bash
set -euo pipefail
bash "$(dirname "$0")/verify-fresh-postgres.sh" milestone_two
