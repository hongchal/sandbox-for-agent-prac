#!/usr/bin/env python3
"""Generate thumbnail images from a PPTX file.

Usage: python3 thumbnail.py presentation.pptx [output_dir]

Converts PPTX → PDF → JPEG thumbnails using LibreOffice and pdftoppm.
Output: slide-01.jpg, slide-02.jpg, ... in the output directory.
"""

import subprocess
import sys
import os
import tempfile
import glob


def main():
    if len(sys.argv) < 2:
        print("Usage: python3 thumbnail.py <input.pptx> [output_dir]")
        sys.exit(1)

    input_file = os.path.abspath(sys.argv[1])
    output_dir = sys.argv[2] if len(sys.argv) > 2 else os.path.dirname(input_file) or "."
    output_dir = os.path.abspath(output_dir)

    if not os.path.exists(input_file):
        print(f"Error: File not found: {input_file}")
        sys.exit(1)

    os.makedirs(output_dir, exist_ok=True)
    base_name = os.path.splitext(os.path.basename(input_file))[0]

    try:
        with tempfile.TemporaryDirectory() as tmp_dir:
            # Step 1: PPTX → PDF via LibreOffice
            print(f"Converting {input_file} to PDF...")
            result = subprocess.run(
                ["soffice", "--headless", "--convert-to", "pdf", "--outdir", tmp_dir, input_file],
                capture_output=True, text=True, timeout=120
            )
            if result.returncode != 0:
                print(f"LibreOffice error: {result.stderr}")
                sys.exit(1)

            pdf_file = os.path.join(tmp_dir, f"{base_name}.pdf")
            if not os.path.exists(pdf_file):
                # LibreOffice sometimes names differently
                pdfs = glob.glob(os.path.join(tmp_dir, "*.pdf"))
                if pdfs:
                    pdf_file = pdfs[0]
                else:
                    print("Error: PDF conversion failed — no PDF produced")
                    sys.exit(1)

            # Step 2: PDF → JPEG images via pdftoppm
            print("Converting PDF to slide images...")
            output_prefix = os.path.join(output_dir, "slide")
            result = subprocess.run(
                ["pdftoppm", "-jpeg", "-r", "150", pdf_file, output_prefix],
                capture_output=True, text=True, timeout=120
            )
            if result.returncode != 0:
                print(f"pdftoppm error: {result.stderr}")
                sys.exit(1)
    except FileNotFoundError as e:
        print(f"Error: Required command not found: {e}")
        print("Make sure 'soffice' (LibreOffice) and 'pdftoppm' (poppler-utils) are installed.")
        sys.exit(1)
    except subprocess.TimeoutExpired:
        print("Error: Conversion timed out after 120 seconds")
        sys.exit(1)

    # List generated files
    images = sorted(glob.glob(os.path.join(output_dir, "slide-*.jpg")))
    print(f"Generated {len(images)} slide images:")
    for img in images:
        print(f"  {img}")


if __name__ == "__main__":
    main()
