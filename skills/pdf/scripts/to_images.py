#!/usr/bin/env python3
"""Convert a PDF file to individual page JPEG images.

Usage: python3 to_images.py document.pdf [output_dir]

Requires: poppler-utils (pdftoppm).
"""

import subprocess
import sys
import os
import glob


def main():
    if len(sys.argv) < 2:
        print("Usage: python3 to_images.py <input.pdf> [output_dir]")
        sys.exit(1)

    input_file = os.path.abspath(sys.argv[1])
    output_dir = sys.argv[2] if len(sys.argv) > 2 else os.path.dirname(input_file) or "."
    output_dir = os.path.abspath(output_dir)

    if not os.path.exists(input_file):
        print(f"Error: File not found: {input_file}")
        sys.exit(1)

    os.makedirs(output_dir, exist_ok=True)

    output_prefix = os.path.join(output_dir, "page")
    try:
        result = subprocess.run(
            ["pdftoppm", "-jpeg", "-r", "150", input_file, output_prefix],
            capture_output=True, text=True, timeout=120
        )
    except FileNotFoundError:
        print("Error: 'pdftoppm' (poppler-utils) is not installed or not in PATH.")
        sys.exit(1)
    except subprocess.TimeoutExpired:
        print("Error: Conversion timed out after 120 seconds")
        sys.exit(1)

    if result.returncode != 0:
        print(f"Error: {result.stderr}")
        sys.exit(1)

    images = sorted(glob.glob(os.path.join(output_dir, "page-*.jpg")))
    print(f"Created {len(images)} page images in {output_dir}/")
    for img in images:
        print(f"  {os.path.basename(img)}")


if __name__ == "__main__":
    main()
