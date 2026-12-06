#!/usr/bin/env python3
"""Generate a small, deterministic set of test media (needs ffmpeg, vips, exiftool, Pillow).

    python3 scripts/make_fixtures.py /tmp/media

Covers jpg (EXIF orientation + GPS), png, webp, tiff, bmp, animated gif, heic, a Live Photo pair
(IMG_5000.heic + IMG_5000.mov), mp4/mov(HEVC)/mkv/webm/avi, a phone video with a rotation matrix,
and two files that must be rejected (fake.jpg, notes.txt).
"""
import os, subprocess, sys
from PIL import Image, ImageDraw

out = sys.argv[1] if len(sys.argv) > 1 else "/tmp/media"
os.makedirs(out, exist_ok=True)
P = lambda n: os.path.join(out, n)

def run(*a):
    subprocess.run(a, check=True, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)

def scene(w, h, top, bottom, label=""):
    """Vertical gradient with some shapes so thumbnails/embeddings have something to see."""
    im = Image.new("RGB", (w, h))
    px = im.load()
    for y in range(h):
        t = y / max(1, h - 1)
        c = tuple(int(top[i] * (1 - t) + bottom[i] * t) for i in range(3))
        for x in range(0, w, 1):
            px[x, y] = c
    d = ImageDraw.Draw(im)
    d.ellipse([w * .55, h * .1, w * .75, h * .1 + w * .2], fill=(255, 220, 90))
    d.polygon([(0, h), (w * .3, h * .55), (w * .6, h)], fill=(40, 70, 60))
    if label:
        d.text((w * .05, h * .05), label, fill=(255, 255, 255))
    return im

# stills ---------------------------------------------------------------------------------------
scene(4000, 3000, (30, 60, 140), (240, 150, 90), "IMG_2001").save(P("IMG_2001.jpg"), quality=88)
run("exiftool", "-overwrite_original", "-Make=Canon", "-Model=EOS R5", "-DateTimeOriginal=2023:07:01 10:11:12",
    "-Orientation#=6", "-GPSLatitude=51.5072", "-GPSLatitudeRef=N", "-GPSLongitude=0.1276", "-GPSLongitudeRef=W", P("IMG_2001.jpg"))
Image.new("RGB", (1600, 900), (70, 140, 220)).save(P("sky_blue.png"))
Image.new("RGB", (1200, 800), (240, 210, 40)).save(P("yellow.webp"), quality=85)
Image.new("RGB", (2000, 1500), (40, 170, 70)).save(P("green.tiff"))
scene(640, 480, (200, 200, 200), (90, 90, 90)).save(P("plain.bmp"))
frames = [Image.new("RGB", (320, 240), (i * 30, 255 - i * 30, 90)).quantize(colors=16) for i in range(8)]
frames[0].save(P("anim.gif"), save_all=True, append_images=frames[1:], duration=120, loop=0, optimize=False)
scene(3024, 4032, (120, 80, 160), (250, 190, 120)).save("/tmp/_heic_src.jpg", quality=85)
run("vips", "copy", "/tmp/_heic_src.jpg", P("IMG_5000.heic") + "[Q=60]")
os.remove("/tmp/_heic_src.jpg")

# videos -----------------------------------------------------------------------------------------
def video(name, size, rate, dur, vcodec, audio=True, extra=()):
    cmd = ["ffmpeg", "-y", "-v", "error", "-f", "lavfi", "-i", f"testsrc2=size={size}:rate={rate}:duration={dur}"]
    if audio:
        cmd += ["-f", "lavfi", "-i", f"sine=frequency=440:duration={dur}"]
    cmd += ["-c:v", vcodec, "-pix_fmt", "yuv420p", *extra]
    cmd += ["-c:a", "aac", "-shortest"] if audio else ["-an"]
    run(*cmd, P(name))

video("clip_h264.mp4", "1280x720", 30, 6, "libx264")
video("clip_hevc.mov", "1920x1080", 24, 4, "libx265", extra=("-tag:v", "hvc1", "-x265-params", "log-level=none"))
video("clip_bars.mkv", "640x360", 25, 3, "libx264")
video("clip_vp9.webm", "480x270", 20, 3, "libvpx-vp9", audio=False, extra=("-b:v", "400k"))
video("clip_old.avi", "640x480", 25, 3, "mpeg4", audio=False)
video("IMG_5000.mov", "640x360", 30, 2, "libx264")           # Live Photo companion: same name, same upload batch
video("_phone.mp4", "1280x720", 30, 2, "libx264")
run("ffmpeg", "-y", "-v", "error", "-display_rotation", "90", "-i", P("_phone.mp4"), "-c", "copy", P("rotated_phone.mp4"))
os.remove(P("_phone.mp4"))

# HDR video -------------------------------------------------------------------------------------------
# Built from an SDR clip by re-encoding it as 10-bit BT.2020 PQ (HDR10-style) and HLG (iPhone-style) so the
# tone-mapped result can be compared against the known SDR picture. Needs ffmpeg with zscale (libzimg).
try:
    run("ffmpeg", "-y", "-v", "error", "-f", "lavfi", "-i", "testsrc2=size=640x360:rate=25:duration=3", "-c:v", "libx264", "-pix_fmt", "yuv420p",
        "-color_primaries", "bt709", "-color_trc", "bt709", "-colorspace", "bt709", P("_sdr_ref.mp4"))
    for name, trc in (("hdr_pq.mp4", "smpte2084"), ("hdr_hlg.mov", "arib-std-b67")):
        run("ffmpeg", "-y", "-v", "error", "-i", P("_sdr_ref.mp4"), "-vf",
            f"zscale=t=linear:npl=100,format=gbrpf32le,zscale=p=bt2020,zscale=t={trc}:m=bt2020nc:r=tv,format=yuv420p10le",
            "-c:v", "libx265", "-pix_fmt", "yuv420p10le", "-x265-params", f"log-level=error:colorprim=bt2020:transfer={trc}:colormatrix=bt2020nc",
            "-color_primaries", "bt2020", "-color_trc", trc, "-colorspace", "bt2020nc", "-tag:v", "hvc1", P(name))
except subprocess.CalledProcessError:
    print("  (skipping HDR fixtures: ffmpeg needs zscale and libx265)")
finally:
    if os.path.exists(P("_sdr_ref.mp4")): os.remove(P("_sdr_ref.mp4"))

# camera RAW ----------------------------------------------------------------------------------------
# Real RAW files can't be synthesised, so fetch two small public ones (needs network; skipped when offline):
#   - a NASA photo shot on a Nikon D3S (public domain, from the rawpy test-suite): full-size embedded JPEG + real sensor data
#   - ExifTool's tiny Panasonic RW2 / Canon CR2 test files: a RW2 with a small embedded JPEG, and a CR2 with no image data at all
import urllib.request
def fetch(url, name):
    try:
        with urllib.request.urlopen(url, timeout=60) as r:
            open(P(name), "wb").write(r.read())
        return True
    except Exception as e:
        print(f"  (skipping RAW fixture {name}: {e})")
        return False
if fetch("https://raw.githubusercontent.com/letmaik/rawpy/main/test/iss030e122639.NEF", "ISS_normal.NEF"):
    import shutil
    for name, args in (("ISS_rot6.NEF", ["-Orientation#=6"]), ("ISS_rot8.NEF", ["-Orientation#=8"]),
                       ("ISS_nopreview.NEF", ["-Orientation#=6", "-JpgFromRaw=", "-PreviewImage="]),   # forces the LibRaw decode path
                       ("ISS_gps.NEF", ["-GPSLatitude=51.5072", "-GPSLatitudeRef=N", "-GPSLongitude=0.1276", "-GPSLongitudeRef=W"])):
        shutil.copy(P("ISS_normal.NEF"), P(name))
        run("exiftool", "-q", "-overwrite_original", *args, P(name))
EXIFTOOL_IMAGES = "https://raw.githubusercontent.com/exiftool/exiftool/master/t/images/"
fetch(EXIFTOOL_IMAGES + "Panasonic.rw2", "Panasonic.rw2")
fetch(EXIFTOOL_IMAGES + "CanonRaw.cr2", "stub_no_image_data.cr2")

# files that must be refused ----------------------------------------------------------------------
open(P("fake.jpg"), "w").write("<html>not really an image</html>\n")
open(P("notes.txt"), "w").write("hello")
print(f"{len(os.listdir(out))} fixtures in {out}")
