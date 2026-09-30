#!/usr/bin/env bash
set -euo pipefail

script_dir=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
bash "$script_dir/verify-fresh-postgres.sh" milestone_seven
bash "$script_dir/verify-compose-migrations.sh"
bash "$script_dir/verify-local-assets.sh"

echo "Milestone 7 local photo workflow verification passed"
