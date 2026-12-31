#!/usr/bin/env bash
# id-digests.sh COUNT.json...: one line per storecheck count file, with the
# SHA-256 of its sorted entity IDs and of its sorted generated-embedding IDs.
# "full" is the whole ID, for files of one store. "suffix" leaves out
# org.platform, which every fresh store mints for itself, for separate stores.
set -euo pipefail
digest() { LC_ALL=C sort | shasum -a 256 | cut -d' ' -f1; }
for f in "$@"; do
	jq -cn --arg file "$(basename "$(dirname "$f")")/$(basename "$f")" --argjson n "$(jq '.entity_ids | length' "$f")" \
		--arg authority "$(jq -r '.entity_ids[]' "$f" | cut -d. -f1,2 | sort -u | paste -sd, -)" \
		--arg ef "$(jq -r '.entity_ids[]' "$f" | digest)" --arg es "$(jq -r '.entity_ids[]' "$f" | cut -d. -f3- | digest)" \
		--argjson g "$(jq '.embedding_ids.generated // [] | length' "$f")" \
		--arg gs "$(jq -r '.embedding_ids.generated[]?' "$f" | cut -d. -f3- | digest)" \
		'{file: $file, authority: $authority, entities: $n, entity_full: $ef, entity_suffix: $es, generated: $g}
		 + if $g > 0 then {generated_suffix: $gs} else {} end'
done
