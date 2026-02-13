#!/usr/bin/env python3
"""Convert a DOCX file to PDF using LibreOffice.

Usage: python3 to_pdf.py document.docx [output_dir]
"""

import subprocess
import sys
import os
import glob


def main():
    if len(sys.argv) < 2:
        print("Usage: python3 to_pdf.py <input.docx> [output_dir]")
        sys.exit(1)

    input_file = os.path.abspath(sys.argv[1])
    output_dir = sys.argv[2] if len(sys.argv) > 2 else os.path.dirname(input_file) or "."
    output_dir = os.path.abspath(output_dir)

    if not os.path.exists(input_file):
        print(f"Error: File not found: {input_file}")
        sys.exit(1)

    os.makedirs(output_dir, exist_ok=True)

    try:
        result = subprocess.run(
            ["soffice", "--headless", "--convert-to", "pdf", "--outdir", output_dir, input_file],
            capture_output=True, text=True, timeout=120
        )
    except FileNotFoundError:
        print("Error: 'soffice' (LibreOffice) is not installed or not in PATH.")
        sys.exit(1)
    except subprocess.TimeoutExpired:
        print("Error: Conversion timed out after 120 seconds")
        sys.exit(1)

    if result.returncode != 0:
        print(f"Error: {result.stderr}")
        sys.exit(1)

    base_name = os.path.splitext(os.path.basename(input_file))[0]
    pdf_file = os.path.join(output_dir, f"{base_name}.pdf")

    if os.path.exists(pdf_file):
        print(f"Created {pdf_file}")
    else:
        pdfs = glob.glob(os.path.join(output_dir, "*.pdf"))
        if pdfs:
            print(f"Created {pdfs[0]}")
        else:
            print("Error: PDF conversion failed — no output produced")
            sys.exit(1)


if __name__ == "__main__":
    main()
