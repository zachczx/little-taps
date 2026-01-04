import subprocess
import time
import os
import argparse
from datetime import datetime, timedelta
from PIL import Image, ImageChops

# ================= CONFIGURATION =================
# DEFAULT START TIME
DEFAULT_START_TIME = "11:00:00"

# OUTPUT FOLDER
LOCAL_OUTPUT_DIR = "./downloaded_messages"

# ADB SETTINGS
ADB_ID = "emulator-5554"
PHONE_SAVE_DIR = "/storage/emulated/0/Pictures/"

# COORDINATES (Pixel 8 Pro Emulated)
# Download Icon (Bottom Right)
BTN_DOWNLOAD_X, BTN_DOWNLOAD_Y = 1263, 2810
BTN_CLOSE_X, BTN_CLOSE_Y = 112, 253

# Swipe Coordinates (Right to Left -> Next Image)
SWIPE_Y = 1600
SWIPE_START_X = 1000
SWIPE_END_X = 300
SWIPE_DURATION = 400

# --- DELAYS (UPDATED) ---
DELAY_DOWNLOAD_WAIT = 3.5  # Give the app a moment to settle after download
DELAY_SWIPE_WAIT = 3.0    # Wait for the sliding animation to finish
# =================================================


def adb_run(cmd):
    full_cmd = f"adb -s {ADB_ID} {cmd}"
    try:
        return subprocess.run(full_cmd, shell=True, capture_output=True, text=True, timeout=10).stdout.strip()
    except:
        return ""


def adb_pull_visible(remote, local):
    return subprocess.run(
        f'adb pull "{remote}" "{local}"',
        shell=True,
        stdout=subprocess.DEVNULL,
        stderr=subprocess.DEVNULL
    ).returncode == 0


def tap(x, y):
    adb_run(f"shell input tap {x} {y}")


def swipe_next():
    adb_run(
        f"shell input swipe {SWIPE_START_X} {SWIPE_Y} {SWIPE_END_X} {SWIPE_Y} {SWIPE_DURATION}")
    time.sleep(DELAY_SWIPE_WAIT)


def get_current_timestamp(base_dt, offset_seconds):
    current_dt = base_dt + timedelta(seconds=offset_seconds)
    return current_dt.strftime("%Y:%m:%d %H:%M:%S"), current_dt.strftime("%H%M%S")


def write_metadata(filepath, exif_timestamp):
    subprocess.run([
        "exiftool",
        f"-DateTimeOriginal={exif_timestamp}",
        f"-CreateDate={exif_timestamp}",
        f"-FileModifyDate={exif_timestamp}",
        "-overwrite_original",
        filepath
    ], stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)


def is_size_similar(file_a, file_b, threshold=2048):
    """
    Returns True if files are roughly the same size (within threshold bytes).
    """
    try:
        size_a = os.path.getsize(file_a)
        size_b = os.path.getsize(file_b)
        return abs(size_a - size_b) <= threshold
    except OSError:
        return False


def is_visually_identical(file_a, file_b):
    """
    Strict pixel comparison using Pillow.
    Only runs if we already know sizes are suspicious.
    """
    try:
        img1 = Image.open(file_a).convert('RGB')
        img2 = Image.open(file_b).convert('RGB')

        # If dimensions differ, Pillow will raise an error (caught below)
        diff = ImageChops.difference(img1, img2)

        # Returns True if difference is 0 (Pure Black)
        return diff.getbbox() is None
    except Exception:
        # If we can't compare them (e.g. different dimensions), they aren't identical.
        return False


def main():
    parser = argparse.ArgumentParser(description="Sequential Downloader")
    parser.add_argument("date", help="Date of the album (Format: YYYY-MM-DD)")
    args = parser.parse_args()
    batch_date = args.date

    if not os.path.exists(LOCAL_OUTPUT_DIR):
        os.makedirs(LOCAL_OUTPUT_DIR)

    full_start_str = f"{batch_date} {DEFAULT_START_TIME}"
    try:
        start_dt = datetime.strptime(full_start_str, "%Y-%m-%d %H:%M:%S")
    except ValueError:
        print("❌ Error: Date format must be YYYY-MM-DD")
        return

    print(f"=== Tolerant Downloader (Ignores Single Glitches) ===")
    print(f"📅 Target Date: {batch_date}")
    print("👉 Open the FIRST photo and press ENTER...")
    input()

    photo_count = 0

    last_local_path = None
    consecutive_errors = 0   # Combined counter for "No File" or "Duplicate"

    try:
        while True:
            exif_time_str, filename_time_str = get_current_timestamp(
                start_dt, photo_count)
            print(f"[{photo_count+1}] Downloading... ", end="", flush=True)

            before_files = adb_run(f"shell ls -t {PHONE_SAVE_DIR}").split('\n')

            tap(BTN_DOWNLOAD_X, BTN_DOWNLOAD_Y)
            time.sleep(DELAY_DOWNLOAD_WAIT)

            after_files = adb_run(f"shell ls -t {PHONE_SAVE_DIR}").split('\n')

            new_file = None
            for file in after_files:
                file = file.strip()
                if file and file not in before_files:
                    new_file = file
                    break

            if new_file:
                ext = os.path.splitext(new_file)[1]
                local_filename = f"{batch_date}_{filename_time_str}_{photo_count:03d}{ext}"
                remote_path = f"{PHONE_SAVE_DIR}{new_file}"
                local_path = os.path.join(LOCAL_OUTPUT_DIR, local_filename)

                if adb_pull_visible(remote_path, local_path):

                    # === VISUAL CHECK ===
                    is_duplicate = False

                    if last_local_path:
                        # 1. CHEAP CHECK: Are sizes even close?
                        if is_size_similar(local_path, last_local_path):
                            # 2. EXPENSIVE CHECK: Are pixels identical?
                            if is_visually_identical(local_path, last_local_path):
                                is_duplicate = True

                    if is_duplicate:
                        print("⚠️ Duplicate. Retrying...")
                        os.remove(local_path)
                        adb_run(f"shell rm \"{remote_path}\"")

                        # Increment Error Count
                        consecutive_errors += 1
                        if consecutive_errors >= 2:
                            print(
                                "\n🛑 STOPPING: Duplicate Detected")
                            tap(BTN_CLOSE_X, BTN_CLOSE_Y)
                            print(f"\n🟢 {batch_date}: {photo_count}\n\n")
                            break

                        # IMPORTANT: Swipe again to try and fix the lag
                        swipe_next()
                        continue  # Skip the rest of this loop

                    # If we get here, it's a valid new image
                    consecutive_errors = 0
                    last_local_path = local_path
                    # ====================

                    write_metadata(local_path, exif_time_str)
                    adb_run(f"shell rm \"{remote_path}\"")
                    print(f"✅ Saved")
                else:
                    print("❌ Pull Failed")
            else:
                consecutive_errors += 1
                print(f"⚠️ No new file ({consecutive_errors}/3)")

                if consecutive_errors >= 3:
                    print("\n🛑 STOPPING: No new files found for 3 consecutive swipes.")
                    break

            swipe_next()
            photo_count += 1

    except KeyboardInterrupt:
        print(f"\n🛑 Stopped by user. Processed {photo_count} photos.")


if __name__ == "__main__":
    main()
