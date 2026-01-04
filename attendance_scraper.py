import subprocess
import time
import os
import xml.etree.ElementTree as ET
import re
from datetime import datetime

# ================= CONFIGURATION =================
ADB_ID = "emulator-5554"
PHONE_SAVE_DIR = "/storage/emulated/0/Pictures/" 
LOCAL_OUTPUT_DIR = "./downloaded_photos"

# RESOURCE ID FOR DATE ON THE *GRID* VIEW
GRID_DATE_RESOURCE_ID = "com.taidii.diibear.busybees:id/tv_Date"
DROP_OFF_RESOURCE_ID = "com.taidii.diibear.busybees:id/tv_drop_off_time"
PICK_UP_RESOURCE_ID = "com.taidii.diibear.busybees:id/tv_pick_up_time"

'''
##################################
# Physical Pixel 8 Pro
##################################
# COORDINATES (Verified)
LEFT_IMG_X, LEFT_IMG_Y = 353, 1080
RIGHT_IMG_X, RIGHT_IMG_Y = 998, 1122

BTN_DOWNLOAD_X, BTN_DOWNLOAD_Y = 1224, 2834
BTN_CLOSE_X, BTN_CLOSE_Y = 108, 89
BTN_PREV_PAGE_X, BTN_PREV_PAGE_Y = 128, 465
'''
##################################
# Emulated Pixel 8 Pro
##################################
# COORDINATES (Verified)
LEFT_IMG_X, LEFT_IMG_Y = 353, 1264
RIGHT_IMG_X, RIGHT_IMG_Y = 1011, 1234

BTN_DOWNLOAD_X, BTN_DOWNLOAD_Y = 1257, 2798
BTN_CLOSE_X, BTN_CLOSE_Y = 115, 247
BTN_PREV_PAGE_X, BTN_PREV_PAGE_Y = 103, 526

# DELAYS (Faster, since we don't read text inside the photo)
DELAY_CLICK = 0.8
DELAY_TRANSITION = 1.5 
DELAY_DOWNLOAD = 1
# =================================================

def adb_run(cmd):
    full_cmd = f"adb -s {ADB_ID} {cmd}"
    return subprocess.run(full_cmd, shell=True, capture_output=True, text=True).stdout.strip()

def adb_pull_visible(remote, local):
    print(f"      [ADB] Attempting pull: {remote} -> {local}")
    result = subprocess.run(f'adb pull "{remote}" "{local}"', shell=True)
    return result.returncode == 0

def tap(x, y):
    adb_run(f"shell input tap {x} {y}")
    time.sleep(DELAY_CLICK)

def press_back_button():
    print("   🔙 Pressing Hardware Back Button...")
    adb_run("shell input keyevent 4")
    time.sleep(DELAY_TRANSITION)

def is_grid_view_active():
    """Checks if the Grid Date ID is visible on screen."""
    try:
        adb_run("shell uiautomator dump /data/local/tmp/ui.xml")
        adb_run("pull /data/local/tmp/ui.xml ui_dump.xml")
        tree = ET.parse('ui_dump.xml')
        for node in tree.getroot().iter('node'):
            if node.attrib.get('resource-id') == GRID_DATE_RESOURCE_ID:
                return True
    except:
        pass
    return False

def ensure_grid_view():
    print("   👀 Verifying we are on Grid View...")
    for i in range(3):
        if is_grid_view_active():
            return True 
        print(f"      ... waiting for grid text (attempt {i+1}/3)...")
        time.sleep(2.0)

    print("   ⚠️ Still not seeing Grid. Now attempting recovery...")
    tap(BTN_CLOSE_X, BTN_CLOSE_Y) 
    time.sleep(2.5)

    if is_grid_view_active():
        return True

    print("      -> Pressing Hardware Back...")
    press_back_button()
    time.sleep(2.5)

    if is_grid_view_active():
        return True

    print("   ❌ CRITICAL: Could not return to Grid View.")
    raise Exception("FATAL ERROR: Script is lost! Could not find Grid View.")

def get_page_details():
    """Scrapes Date, Drop-off, and Pick-up all at once."""
    details = { "date": None, "drop_off": "00:00", "pick_up": "00:00" }

    try:
        adb_run("shell uiautomator dump /data/local/tmp/ui.xml")
        adb_run("pull /data/local/tmp/ui.xml ui_dump.xml")
        tree = ET.parse('ui_dump.xml')
        
        for node in tree.getroot().iter('node'):
            res_id = node.attrib.get('resource-id')
            text_val = node.attrib.get('text')

            if not res_id or not text_val: continue

            if res_id == GRID_DATE_RESOURCE_ID:
                details["date"] = text_val # e.g., "30 Oct 2025"
            elif res_id == DROP_OFF_RESOURCE_ID:
                details["drop_off"] = text_val # e.g., "08:45"
            elif res_id == PICK_UP_RESOURCE_ID:
                details["pick_up"] = text_val # e.g., "17:30"
                
    except Exception as e:
        print(f"   ⚠️ XML Parse Error: {e}")
    
    print(f"   📅 Date: {details['date']} | Drop: {details['drop_off']} | Pick: {details['pick_up']}")
    return details

def is_valid_time(time_str):
    """
    Returns True if the time string looks like a valid timestamp.
    Returns False for '00:00', empty strings, or placeholders like '--:--'.
    """
    if not time_str: 
        return False
    
    clean_str = time_str.strip()
    
    # List of invalid placeholders
    invalid_markers = ["00:00", "--:--", "null", "none"]
    
    if clean_str in invalid_markers:
        return False
        
    # Must have a colon and at least one digit
    return ":" in clean_str and any(char.isdigit() for char in clean_str)

def parse_datetime(date_str, time_str):
    """Robust Parser: Handles multiple date formats and cleans bad inputs."""
    try:
        if not date_str: return None
        
        clean_date = date_str.strip().replace("--", "-")
        full_str = f"{clean_date} {time_str}"
        
        formats_to_try = [
            "%d %b %Y %H:%M",  # 18 Dec 2025 08:32
            "%Y-%m-%d %H:%M",  # 2025-12-18 08:32
            "%Y/%m/%d %H:%M", 
            "%d-%m-%Y %H:%M" 
        ]
        
        for fmt in formats_to_try:
            try:
                dt = datetime.strptime(full_str, fmt)
                return dt.strftime("%Y:%m:%d %H:%M:%S")
            except ValueError:
                continue 
                
        print(f"      ⚠️ Date Parse Failed. Input: '{full_str}'")
        return None

    except Exception as e:
        print(f"      ⚠️ Critical Date Error ({date_str} {time_str}): {e}")
        return None

def write_metadata(filepath, date_str, time_str):
    """Uses ExifTool to write Date Taken"""
    exif_timestamp = parse_datetime(date_str, time_str)
    
    if exif_timestamp:
        print(f"      Writing Metadata: {exif_timestamp}")
        subprocess.run([
            "exiftool", 
            f"-DateTimeOriginal={exif_timestamp}", 
            f"-CreateDate={exif_timestamp}", 
            f"-FileModifyDate={exif_timestamp}", 
            f"-FileCreateDate={exif_timestamp}", 
            "-overwrite_original",
            filepath
        ], stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
    else:
        print("      ⚠️ Skipping Metadata (invalid date)")

def process_image(x, y, position_name, page_details):
    print(f"[{position_name.upper()}] Opening...")
    tap(x, y)
    time.sleep(DELAY_TRANSITION)

    print("   -> Downloading...")
    before_files = adb_run(f"shell ls -t {PHONE_SAVE_DIR}").split('\n')
    
    tap(BTN_DOWNLOAD_X, BTN_DOWNLOAD_Y)
    time.sleep(DELAY_DOWNLOAD)
    
    after_files = adb_run(f"shell ls -t {PHONE_SAVE_DIR}").split('\n')
    
    # Find NEW file
    new_file = None
    for file in after_files:
        if file and file not in before_files:
            new_file = file.strip()
            break
    
    if new_file:
        ext = os.path.splitext(new_file)[1]
        
        if position_name == "left":
            time_val = page_details['drop_off']
        else:
            time_val = page_details['pick_up']

        safe_date = page_details["date"].replace(" ", "")
        safe_time = time_val.replace(":", "")
        local_name = f"{safe_date}_{safe_time}_{position_name}{ext}"
        
        remote_path = f"{PHONE_SAVE_DIR}{new_file}"
        local_path = os.path.join(LOCAL_OUTPUT_DIR, local_name)
        
        if adb_pull_visible(remote_path, local_path):
            print(f"   ✅ Saved: {local_name}")
            write_metadata(local_path, page_details["date"], time_val)
        
        print("   -> Closing...")
        tap(BTN_CLOSE_X, BTN_CLOSE_Y)
    else:
        print("   ⚠️ No new file detected")

    ensure_grid_view()

def main():
    if not os.path.exists(LOCAL_OUTPUT_DIR): os.makedirs(LOCAL_OUTPUT_DIR)
    
    try:
        subprocess.run(["exiftool", "-ver"], stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
    except FileNotFoundError:
        print("❌ ERROR: ExifTool not found. Please install it first.")
        return

    print(f"=== Starting Scraper (Smart Skip Enabled) ===")
    cycle = 1
    
    try:
        while True:
            print(f"\n--- Cycle {cycle} ---")
            
            if not is_grid_view_active():
                ensure_grid_view()

            page_details = get_page_details()
            
            # --- INTELLIGENT SKIPPING LOGIC ---
            
            # Left = Drop Off Time
            if is_valid_time(page_details['drop_off']):
                 process_image(LEFT_IMG_X, LEFT_IMG_Y, "left", page_details)
            else:
                 print(f"   [LEFT] Skipping (No Drop-off time detected: {page_details['drop_off']})")
            
            # Right = Pick Up Time
            if is_valid_time(page_details['pick_up']):
                process_image(RIGHT_IMG_X, RIGHT_IMG_Y, "right", page_details)
            else:
                print(f"   [RIGHT] Skipping (No Pick-up time detected: {page_details['pick_up']})")
            
            # ----------------------------------

            print(">>> Navigating Previous...")
            if ensure_grid_view():
                tap(BTN_PREV_PAGE_X, BTN_PREV_PAGE_Y)
                time.sleep(3.0) 
                cycle += 1
            else:
                break

    except KeyboardInterrupt:
        print("\nStopped.")

if __name__ == "__main__":
    main()