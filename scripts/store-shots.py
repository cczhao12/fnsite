#!/usr/bin/env python3
"""合成提交飞牛应用商店用的截图（电脑、手机、平板各 8 张）：浅色背景、标题、一句说明，下面是应用截图。

用法：python scripts/store-shots.py <素材目录> <输出目录> [名字 ...]

- 素材目录下按设备分 desktop/、phone/、pad/，有哪个就合成哪个，输出到 <输出目录>/<设备>/。
- 素材就是 screenshots/<设备>/ 里的截图：亮色 <名字>-light.png，暗色 <名字>.png。
  电脑是应用窗口（默认 1100×640）四周带一圈壁纸，合成时裁掉；手机和平板是真机截图裁掉状态栏。
- 第一张 home 是左亮右暗的斜切图，另外需要 home-dark.png。
- 需要本机 Python 装有 Pillow，以及微软雅黑字体（Windows 自带）。
"""
import os
import sys

from PIL import Image, ImageDraw, ImageFilter, ImageFont

# 开发者中心三种设备分开上传，同样 8 页：画布大小、截图宽度和顶端位置、圆角、标题和说明的字号与位置
DEVICES = {
    'desktop': dict(border=30 / 1434, size=(1920, 1080), win_w=1320, top=262, radius=19, title=(76, 118), caption=(36, 196)),
    'phone': dict(size=(750, 1624), win_w=610, top=270, radius=44, title=(60, 120), caption=(30, 190)),
    'pad': dict(size=(1600, 1200), win_w=1320, top=250, radius=28, title=(68, 112), caption=(32, 182)),
}

# （窗口图名字, 标题, 说明）：第一张是封面，标题用应用名，其余用页面名
SHOTS = [
    ('home', '站点管理', '证书、反向代理、静态目录，一处管理'),
    ('sites', '站点', '反向代理和静态目录，80 / 443 也能用'),
    ('site-dialog', '新增站点', '填好域名和后端，证书自动匹配'),
    ('certs', '证书', 'DNS 验证申请泛域名证书，到期自动续期'),
    ('clients', '客户端证书', 'mTLS 客户端证书，只让自己的设备访问'),
    ('creds', 'DNS 凭据', '支持阿里云、腾讯云、Cloudflare'),
    ('logs', '日志', '操作和证书事件都有记录'),
    ('settings', '设置', '默认端口、DNS 检查服务器、ACME 邮箱'),
]

FONT_DIR = os.path.join(os.environ.get('WINDIR', r'C:\Windows'), 'Fonts')
FONT_BOLD = os.path.join(FONT_DIR, 'msyhbd.ttc')
FONT_REG = os.path.join(FONT_DIR, 'msyh.ttc')


SS = 4  # 遮罩先放大这么多倍画，再缩小，边缘平滑没有锯齿


def smooth_mask(size: tuple[int, int], draw) -> Image.Image:
    """在 SS 倍大小上用 draw(ImageDraw, 缩放倍数) 画遮罩，再缩回原大小。"""
    big = Image.new('L', (size[0] * SS, size[1] * SS), 0)
    draw(ImageDraw.Draw(big), SS)
    return big.resize(size, Image.LANCZOS)


def background(W: int, H: int) -> Image.Image:
    """从上到下由白渐变到淡蓝，左上和右下各一团很淡的品牌蓝光晕。"""
    k = W / 1920
    top, bottom = (250, 251, 255), (232, 239, 252)
    bg = Image.new('RGB', (W, H))
    d = ImageDraw.Draw(bg)
    for y in range(H):
        t = y / (H - 1)
        d.line([(0, y), (W, y)], fill=tuple(round(a + (b - a) * t) for a, b in zip(top, bottom)))
    glow = Image.new('L', (W, H), 0)
    g = ImageDraw.Draw(glow)
    g.ellipse((-300 * k, -400 * k, 700 * k, 500 * k), fill=70)
    g.ellipse((W - 620 * k, H - 480 * k, W + 380 * k, H + 420 * k), fill=55)
    glow = glow.filter(ImageFilter.GaussianBlur(180 * k))
    blue = Image.new('RGB', (W, H), (22, 119, 255))
    return Image.composite(blue, bg, glow.point(lambda v: v * 0.35))


def unborder(dev: dict, img: Image.Image) -> Image.Image:
    """裁掉截图四周的壁纸边（按宽度的比例）。"""
    m = round(img.width * dev.get('border', 0))
    return img.crop((m, m, img.width - m, img.height - m))


def window(img: Image.Image, width: int) -> Image.Image:
    w, h = img.size
    return img.convert('RGB').resize((width, round(width * h / w)), Image.LANCZOS)


def split(light: Image.Image, dark: Image.Image) -> Image.Image:
    """左亮右暗，分界线从上方偏右斜到下方偏左。"""
    w, h = light.size
    m = smooth_mask((w, h), lambda d, k: d.polygon([(w * 0.5 * k, 0), (w * k, 0), (w * k, h * k), (w * 0.36 * k, h * k)], fill=255))
    return Image.composite(dark, light, m)


def compose(dev: dict, win: Image.Image, title: str, caption: str) -> Image.Image:
    W, H = dev['size']
    img = background(W, H)
    d = ImageDraw.Draw(img)
    (ts, ty), (cs, cy) = dev['title'], dev['caption']
    d.text((W / 2, ty), title, font=ImageFont.truetype(FONT_BOLD, ts), fill=(20, 24, 33), anchor='mm')
    d.text((W / 2, cy), caption, font=ImageFont.truetype(FONT_REG, cs), fill=(78, 89, 105), anchor='mm')

    ww, wh = win.size
    x0, y0, r = (W - ww) // 2, dev['top'], dev['radius']
    mask = smooth_mask((ww, wh), lambda d, k: d.rounded_rectangle((0, 0, ww * k - 1, wh * k - 1), r * k, fill=255))

    off, blur = round(18 * W / 1920 + 6), round(28 * W / 1920 + 8)
    shadow = Image.new('L', (W, H), 0)
    ImageDraw.Draw(shadow).rounded_rectangle((x0, y0 + off, x0 + ww, y0 + wh + off), r, fill=90)
    shadow = shadow.filter(ImageFilter.GaussianBlur(blur))
    img = Image.composite(Image.new('RGB', (W, H), (24, 40, 80)), img, shadow)
    img.paste(win, (x0, y0), mask)
    return img


def main(src: str, out: str, names: list[str]) -> None:
    for device, dev in DEVICES.items():
        d = os.path.join(src, device)
        if not os.path.isdir(d):
            continue
        os.makedirs(os.path.join(out, device), exist_ok=True)
        for i, (name, title, caption) in enumerate(SHOTS, 1):
            if names and name not in names:
                continue
            f = os.path.join(d, f'{name}-light.png')
            if not os.path.exists(f):
                print(f'缺少 {f}，跳过', file=sys.stderr)
                continue
            win = window(unborder(dev, Image.open(f)), dev['win_w'])
            if name == 'home':
                win = split(win, window(unborder(dev, Image.open(os.path.join(d, 'home.png'))), dev['win_w']))
            path = os.path.join(out, device, f'{i:02d}-{name}.png')
            compose(dev, win, title, caption).save(path, optimize=True)
            print(path)


if __name__ == '__main__':
    if len(sys.argv) < 3:
        sys.exit(__doc__)
    main(sys.argv[1], sys.argv[2], sys.argv[3:])
