#!/usr/bin/env bash
# Checks that every Go module in the repository links only the third-party
# modules its allowlist in hack/deps names, and that no package imports an
# internal package of another module.
#
# Allowlist entries are module paths, one per line; `#` starts a comment.
# An entry ending in `/...` matches that module and every module below it.
set -euo pipefail

repo_root=$(git rev-parse --show-toplevel)
cd "$repo_root"
toolkit=$(GOWORK=off go list -m)
export GOWORK=off

modules=(.)
while IFS= read -r -d '' file; do
	directory=${file%/go.mod}
	case "/$directory/" in
	*/testdata/* | */vendor/* | */node_modules/*) continue ;;
	esac
	modules+=("$directory")
done < <(git ls-files -z -- '*/go.mod')

status=0
for module in "${modules[@]}"; do
	if [[ "$module" == . ]]; then
		allowlist=hack/deps/root.txt
	else
		allowlist=hack/deps/${module//\//-}.txt
	fi
	if [[ ! -f "$allowlist" ]]; then
		echo "$module: no allowlist, create $allowlist" >&2
		status=1
		continue
	fi

	listing=$(cd "$module" && go list -buildvcs=false -deps \
		-f '{{.ImportPath}}	{{with .Module}}{{.Path}}{{end}}	{{join .Imports " "}}' ./...)

	disallowed=$(awk -F'\t' -v toolkit="$toolkit" '
		FILENAME == ARGV[1] {
			sub(/#.*/, ""); gsub(/[ \t]/, "")
			if ($0 == "") next
			if ($0 ~ /\/\.\.\.$/) prefixes[substr($0, 1, length($0) - 4)] = 1
			else exact[$0] = 1
			next
		}
		$2 == "" || $2 == toolkit || index($2, toolkit "/") == 1 || seen[$2]++ { next }
		{
			if ($2 in exact) next
			for (p in prefixes) if ($2 == p || index($2, p "/") == 1) next
			print $2
		}
	' "$allowlist" - <<<"$listing" | sort)
	if [[ -n "$disallowed" ]]; then
		echo "$module: links modules $allowlist does not allow:" >&2
		sed 's/^/  /' <<<"$disallowed" >&2
		status=1
	fi

	crossing=$(awk -F'\t' -v toolkit="$toolkit" '
		{ module[$1] = $2; imports[$1] = $3 }
		END {
			for (pkg in module) {
				m = module[pkg]
				if (m != toolkit && index(m, toolkit "/") != 1) continue
				n = split(imports[pkg], list, " ")
				for (i = 1; i <= n; i++) {
					imp = list[i]
					if (imp !~ /\/internal(\/|$)/) continue
					if ((imp in module) && module[imp] != m) print pkg " imports " imp " of " module[imp]
				}
			}
		}
	' <<<"$listing" | sort)
	if [[ -n "$crossing" ]]; then
		echo "$module: imports internal packages of another module:" >&2
		sed 's/^/  /' <<<"$crossing" >&2
		status=1
	fi
done

if [[ "$status" -eq 0 ]]; then
	echo "Dependencies of ${#modules[@]} modules match hack/deps."
fi
exit "$status"
