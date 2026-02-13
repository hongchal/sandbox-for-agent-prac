#!/usr/bin/env python3
"""Repack a directory into a PPTX (ZIP) file.

Usage: python3 pack.py unpacked_dir/ output.pptx
"""

import sys
import os
import zipfile


def main():
    if len(sys.argv) < 3:
        print("Usage: python3 pack.py <unpacked_dir> <output.pptx>")
        sys.exit(1)

    input_dir = sys.argv[1]
    output_file = sys.argv[2]

    if not os.path.isdir(input_dir):
        print(f"Error: Directory not found: {input_dir}")
        sys.exit(1)

    with zipfile.ZipFile(output_file, "w", zipfile.ZIP_DEFLATED) as zf:
        for root, dirs, files in os.walk(input_dir):
            for f in files:
                file_path = os.path.join(root, f)
                arcname = os.path.relpath(file_path, input_dir)
                zf.write(file_path, arcname)

    print(f"Packed {input_dir} → {output_file}")


if __name__ == "__main__":
    main()
