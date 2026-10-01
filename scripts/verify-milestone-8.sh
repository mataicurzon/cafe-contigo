#!/usr/bin/env bash
set -euo pipefail

script_dir=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
bash "$script_dir/verify-fresh-postgres.sh" milestone_eight
bash "$script_dir/verify-milestone-8-migrations.sh"

echo "Milestone 8 live metrics verification passed"
