#!/bin/bash

# Checks the syntax of all PHP files. Exits non-zero on the first errors.

status=0
while IFS= read -r -d '' file; do
    if ! php -l "$file" > /dev/null; then
        php -l "$file"
        status=1
    fi
done < <(find src public tests -name '*.php' -print0)

if [ "$status" -eq 0 ]; then
    echo "No syntax errors detected in PHP files."
fi
exit "$status"