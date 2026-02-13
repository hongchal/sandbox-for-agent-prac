#!/usr/bin/env python3
"""Convert a PPTX file to individual slide JPEG images.

Usage: python3 to_images.py presentation.pptx [output_dir]

Requires: LibreOffice (soffice) and poppler-utils (pdftoppm).
"""

import subprocess
import sys
import os
import tempfile
import glob


def main():
    if len(sys.argv) < 2:
        print("Usage: python3 to_images.py <input.pptx> [output_dir]")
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
            # PPTX → PDF via LibreOffice
            result = subprocess.run(
                ["soffice", "--headless", "--convert-to", "pdf", "--outdir", tmp_dir, input_file],
                capture_output=True, text=True, timeout=120
            )
            if result.returncode != 0:
                print(f"LibreOffice error: {result.stderr}")
                sys.exit(1)

            pdf_file = os.path.join(tmp_dir, f"{base_name}.pdf")
            if not os.path.exists(pdf_file):
                pdfs = glob.glob(os.path.join(tmp_dir, "*.pdf"))
                pdf_file = pdfs[0] if pdfs else None
                if not pdf_file:
                    print("Error: PDF conversion failed — no PDF produced")
                    sys.exit(1)

            # PDF → JPEG via pdftoppm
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

    images = sorted(glob.glob(os.path.join(output_dir, "slide-*.jpg")))
    print(f"Created {len(images)} slide images in {output_dir}/")
    for img in images:
        print(f"  {os.path.basename(img)}")


if __name__ == "__main__":
    main()
