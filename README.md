# Automatically save photos on Small Wonder App (Taidii)

## Init

```
python -m venv .venv 
```
```
.venv\Scripts\activate
```
```
pip install -r requirements.txt
```

For attendance:
```
python attendance_scraper.py
```

For activity feed:
```
python activity_feed.py 2025-12-19
```

## Dependencies
- Python 3.14
- pillow 12.1.0 (PIL)

## Issues
- Sometimes the app can fail to register the swipe. Usually it's because of the length of the swipe, the duration of swipe, or how long it stayed on existing page.
- Videos must be downloaded manually
- Attendance can be done from Dec to Jan. But activities and messages require manual keying in of date and going to the first photo.
- Attendance dates/times are taken from app, activities/messages are set to 11am of the specified date.