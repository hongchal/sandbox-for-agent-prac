#!/usr/bin/env python3
"""Unpack a PPTX (ZIP) file into a directory for manual editing.

Usage: python3 unpack.py input.pptx output_dir/
"""

import sys
import os
import zipfile


def main():
    if len(sys.argv) < 3:
        print("Usage: python3 unpack.py <input.pptx> <output_dir>")
        sys.exit(1)

    input_file = os.path.abspath(sys.argv[1])
    output_dir = os.path.abspath(sys.argv[2])

    if not os.path.exists(input_file):
        print(f"Error: File not found: {input_file}")
        sys.exit(1)

    os.makedirs(output_dir, exist_ok=True)

    try:
        with zipfile.ZipFile(input_file, "r") as zf:
            # Zip Slip protection: validate all paths stay within output_dir
            for member in zf.namelist():
                member_path = os.path.realpath(os.path.join(output_dir, member))
                if not member_path.startswith(os.path.realpath(output_dir) + os.sep) and member_path != os.path.realpath(output_dir):
                    print(f"Error: Unsafe path in archive: {member}")
                    sys.exit(1)
            zf.extractall(output_dir)
    except zipfile.BadZipFile:
        print(f"Error: {input_file} is not a valid ZIP/PPTX file")
        sys.exit(1)

    print(f"Unpacked {input_file} → {output_dir}/")
    # Show structure
    for root, dirs, files in os.walk(output_dir):
        level = root.replace(output_dir, "").count(os.sep)
        indent = "  " * level
        print(f"{indent}{os.path.basename(root)}/")
        sub_indent = "  " * (level + 1)
        for f in files[:10]:
            print(f"{sub_indent}{f}")
        if len(files) > 10:
            print(f"{sub_indent}... and {len(files) - 10} more files")


if __name__ == "__main__":
    main()
