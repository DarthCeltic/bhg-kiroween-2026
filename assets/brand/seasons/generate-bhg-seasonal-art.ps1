param(
    [Parameter(Mandatory = $true)]
    [string]$OutputDirectory
)

$ErrorActionPreference = 'Stop'

# Original BHG seasonal illustrations drawn from geometric primitives with the
# Windows System.Drawing API. This script reads no image inputs and loads no
# packages, fonts, or network resources.
$artSource = @'
using System;
using System.Drawing;
using System.Drawing.Drawing2D;
using System.Drawing.Imaging;
using System.IO;

public static class BHGSeasonalArt
{
    private const int Size = 1254;
    private static Color ColorOf(string hex)
    {
        return ColorTranslator.FromHtml(hex);
    }

    private static void Fill(Graphics g, string color, float x, float y, float w, float h)
    {
        using (var brush = new SolidBrush(ColorOf(color))) g.FillEllipse(brush, x, y, w, h);
    }

    private static void Rectangle(Graphics g, string color, float x, float y, float w, float h)
    {
        using (var brush = new SolidBrush(ColorOf(color))) g.FillRectangle(brush, x, y, w, h);
    }

    private static void RoundRect(Graphics g, string color, float x, float y, float w, float h, float r)
    {
        using (var path = new GraphicsPath())
        using (var brush = new SolidBrush(ColorOf(color)))
        {
            path.AddArc(x, y, r * 2, r * 2, 180, 90);
            path.AddArc(x + w - r * 2, y, r * 2, r * 2, 270, 90);
            path.AddArc(x + w - r * 2, y + h - r * 2, r * 2, r * 2, 0, 90);
            path.AddArc(x, y + h - r * 2, r * 2, r * 2, 90, 90);
            path.CloseFigure();
            g.FillPath(brush, path);
        }
    }

    private static void Line(Graphics g, string color, float width, float x1, float y1, float x2, float y2)
    {
        using (var pen = new Pen(ColorOf(color), width))
        {
            pen.StartCap = LineCap.Round;
            pen.EndCap = LineCap.Round;
            pen.LineJoin = LineJoin.Round;
            g.DrawLine(pen, x1, y1, x2, y2);
        }
    }

    private static void Polygon(Graphics g, string color, params PointF[] points)
    {
        using (var brush = new SolidBrush(ColorOf(color))) g.FillPolygon(brush, points);
    }

    private static void FillPath(Graphics g, string color, Action<GraphicsPath> makePath)
    {
        using (var path = new GraphicsPath())
        using (var brush = new SolidBrush(ColorOf(color)))
        {
            makePath(path);
            g.FillPath(brush, path);
        }
    }

    private static void Star(Graphics g, string color, float cx, float cy, float r, float inner)
    {
        var points = new PointF[10];
        for (int i = 0; i < points.Length; i++)
        {
            double angle = -Math.PI / 2 + i * Math.PI / 5;
            float radius = i % 2 == 0 ? r : inner;
            points[i] = new PointF(cx + (float)Math.Cos(angle) * radius, cy + (float)Math.Sin(angle) * radius);
        }
        Polygon(g, color, points);
    }

    private static void Background(Graphics g, string first, string second)
    {
        using (var brush = new LinearGradientBrush(new System.Drawing.Rectangle(0, 0, Size, Size), ColorOf(first), ColorOf(second), 58f))
            g.FillRectangle(brush, 0, 0, Size, Size);
        using (var pen = new Pen(Color.FromArgb(30, 239, 222, 181), 2f))
        {
            for (int i = 0; i < 6; i++) g.DrawEllipse(pen, 152 + i * 22, 152 + i * 22, 950 - i * 44, 950 - i * 44);
        }
    }

    private static void Save(string path, Action<Graphics> draw)
    {
        using (var bitmap = new Bitmap(Size, Size, PixelFormat.Format32bppArgb))
        using (var graphics = Graphics.FromImage(bitmap))
        {
            graphics.SmoothingMode = SmoothingMode.AntiAlias;
            graphics.PixelOffsetMode = PixelOffsetMode.HighQuality;
            graphics.InterpolationMode = InterpolationMode.HighQualityBicubic;
            graphics.CompositingQuality = CompositingQuality.HighQuality;
            draw(graphics);
            bitmap.Save(path, ImageFormat.Png);
        }
    }

    private static void Classic(string path)
    {
        Save(path, g =>
        {
            Background(g, "#111923", "#3B5360");
            Fill(g, "#20323B", 279, 225, 696, 696);
            using (var pen = new Pen(ColorOf("#D9B975"), 9f)) g.DrawEllipse(pen, 405, 274, 444, 444);
            Line(g, "#E8D6A8", 13, 627, 638, 627, 405);
            Line(g, "#E8D6A8", 13, 488, 516, 627, 405);
            Line(g, "#E8D6A8", 13, 627, 405, 766, 516);
            Line(g, "#E8D6A8", 13, 516, 516, 516, 638);
            Line(g, "#E8D6A8", 13, 738, 516, 738, 638);
            Line(g, "#D9B975", 9, 516, 638, 627, 638);
            Line(g, "#D9B975", 9, 738, 638, 627, 638);
            FillPath(g, "#D7C6A3", p =>
            {
                p.AddPolygon(new[] { new PointF(275, 756), new PointF(627, 709), new PointF(627, 1018), new PointF(291, 966) });
            });
            FillPath(g, "#EFE5CE", p =>
            {
                p.AddPolygon(new[] { new PointF(627, 709), new PointF(979, 756), new PointF(963, 966), new PointF(627, 1018) });
            });
            Line(g, "#897758", 8, 627, 709, 627, 1018);
            Line(g, "#9A8A6B", 5, 348, 829, 535, 805);
            Line(g, "#9A8A6B", 5, 348, 862, 535, 839);
            Line(g, "#B7A784", 5, 718, 805, 906, 829);
            Line(g, "#B7A784", 5, 718, 839, 904, 862);
            Fill(g, "#D9B975", 609, 625, 36, 36);
        });
    }

    private static void Halloween(string path)
    {
        Save(path, g =>
        {
            Background(g, "#21182F", "#773F48");
            Fill(g, "#F0C979", 789, 165, 255, 255);
            Fill(g, "#39223B", 858, 121, 255, 255);
            Polygon(g, "#33243B", new PointF(0, 806), new PointF(218, 670), new PointF(417, 807), new PointF(622, 665), new PointF(826, 812), new PointF(1056, 676), new PointF(1254, 810), new PointF(1254, 1254), new PointF(0, 1254));
            Polygon(g, "#201B31", new PointF(0, 948), new PointF(249, 827), new PointF(495, 962), new PointF(723, 821), new PointF(989, 955), new PointF(1254, 820), new PointF(1254, 1254), new PointF(0, 1254));
            Fill(g, "#D68A43", 456, 457, 342, 342);
            RoundRect(g, "#352936", 485, 594, 284, 396, 34);
            RoundRect(g, "#E8A84F", 524, 633, 206, 312, 16);
            RoundRect(g, "#F7D18A", 562, 676, 130, 230, 8);
            RoundRect(g, "#42313B", 462, 563, 330, 49, 15);
            RoundRect(g, "#42313B", 462, 971, 330, 48, 16);
            Line(g, "#352936", 17, 627, 562, 627, 472);
            Line(g, "#352936", 15, 627, 472, 674, 492);
            Polygon(g, "#E0B568", new PointF(265, 459), new PointF(293, 481), new PointF(327, 479), new PointF(302, 497), new PointF(314, 523), new PointF(286, 509), new PointF(261, 525), new PointF(271, 497), new PointF(247, 481), new PointF(278, 482));
            Polygon(g, "#E0B568", new PointF(965, 436), new PointF(985, 450), new PointF(1010, 447), new PointF(991, 464), new PointF(1000, 486), new PointF(978, 474), new PointF(959, 488), new PointF(966, 465), new PointF(946, 451), new PointF(970, 452));
            Polygon(g, "#171523", new PointF(371, 362), new PointF(397, 379), new PointF(425, 362), new PointF(419, 392), new PointF(431, 410), new PointF(398, 404), new PointF(369, 414), new PointF(380, 390));
        });
    }

    private static void Veterans(string path)
    {
        Save(path, g =>
        {
            Background(g, "#10243A", "#3C5669");
            Fill(g, "#172F45", 267, 190, 720, 720);
            using (var pen = new Pen(ColorOf("#D8B96E"), 6f)) g.DrawEllipse(pen, 332, 255, 590, 590);
            Line(g, "#527B69", 14, 631, 564, 631, 858);
            FillPath(g, "#5C8A6A", p =>
            {
                p.AddBezier(630, 757, 532, 689, 479, 727, 507, 783);
                p.AddBezier(507, 783, 552, 811, 599, 791, 630, 757);
                p.CloseFigure();
            });
            FillPath(g, "#6D9B77", p =>
            {
                p.AddBezier(632, 813, 710, 735, 774, 760, 751, 818);
                p.AddBezier(751, 818, 706, 845, 670, 839, 632, 813);
                p.CloseFigure();
            });
            Fill(g, "#B74342", 524, 389, 174, 174);
            Fill(g, "#D75C52", 573, 352, 160, 160);
            Fill(g, "#C94C4B", 626, 392, 174, 174);
            Fill(g, "#E27562", 558, 439, 170, 170);
            Fill(g, "#A83F43", 610, 447, 175, 175);
            Fill(g, "#E7BD59", 620, 452, 112, 112);
            Fill(g, "#5B4636", 650, 482, 53, 53);
            RoundRect(g, "#E8E0D0", 332, 822, 590, 246, 28);
            RoundRect(g, "#F4EBDC", 357, 847, 540, 197, 22);
            Line(g, "#A7A08F", 5, 429, 924, 814, 924);
            Line(g, "#A7A08F", 5, 429, 963, 752, 963);
            Star(g, "#D9B46A", 816, 318, 45, 20);
        });
    }

    private static void Thanksgiving(string path)
    {
        Save(path, g =>
        {
            Background(g, "#30251E", "#80503A");
            Fill(g, "#A75F36", 255, 275, 744, 744);
            FillPath(g, "#D69A46", p =>
            {
                p.AddBezier(629, 363, 520, 424, 514, 534, 544, 641);
                p.AddBezier(544, 641, 466, 804, 547, 961, 651, 974);
                p.AddBezier(651, 974, 773, 988, 847, 831, 771, 641);
                p.AddBezier(771, 641, 802, 535, 788, 424, 680, 363);
                p.CloseFigure();
            });
            Line(g, "#64452E", 22, 655, 391, 679, 329);
            FillPath(g, "#72804E", p =>
            {
                p.AddBezier(678, 358, 720, 308, 777, 323, 784, 369);
                p.AddBezier(784, 369, 743, 394, 707, 388, 678, 358);
                p.CloseFigure();
            });
            using (var pen = new Pen(ColorOf("#E7BF74"), 18f)) g.DrawEllipse(pen, 765, 702, 212, 212);
            RoundRect(g, "#D9D2C3", 848, 720, 229, 235, 36);
            RoundRect(g, "#76503B", 871, 744, 183, 188, 25);
            Fill(g, "#D4B38A", 882, 752, 161, 36);
            using (var pen = new Pen(ColorOf("#D9D2C3"), 31f)) g.DrawEllipse(pen, 1034, 770, 106, 116);
            RoundRect(g, "#EEE4D1", 255, 848, 367, 173, 16);
            Line(g, "#A69A83", 5, 307, 904, 554, 904);
            Line(g, "#A69A83", 5, 307, 941, 520, 941);
            FillPath(g, "#D67B3C", p =>
            {
                p.AddBezier(261, 423, 174, 421, 144, 513, 221, 562);
                p.AddBezier(221, 562, 294, 554, 324, 484, 261, 423);
                p.CloseFigure();
            });
            Line(g, "#E0B65F", 7, 203, 530, 288, 454);
            FillPath(g, "#7A8A52", p =>
            {
                p.AddBezier(990, 462, 1077, 432, 1122, 496, 1090, 562);
                p.AddBezier(1090, 562, 1021, 576, 981, 535, 990, 462);
                p.CloseFigure();
            });
            Line(g, "#A7A35F", 7, 1008, 550, 1085, 473);
        });
    }

    private static void Christmas(string path)
    {
        Save(path, g =>
        {
            Background(g, "#10272E", "#49695C");
            Fill(g, "#18363B", 249, 224, 756, 756);
            Star(g, "#E8C877", 627, 337, 100, 44);
            Polygon(g, "#376B58", new PointF(627, 420), new PointF(363, 735), new PointF(891, 735));
            Polygon(g, "#2E5B4D", new PointF(627, 568), new PointF(308, 894), new PointF(946, 894));
            Polygon(g, "#254C43", new PointF(627, 714), new PointF(260, 1033), new PointF(994, 1033));
            Rectangle(g, "#B57A4B", 583, 1002, 88, 141);
            Fill(g, "#C95645", 467, 734, 39, 39);
            Fill(g, "#C95645", 783, 817, 42, 42);
            Fill(g, "#C95645", 573, 932, 44, 44);
            Fill(g, "#C95645", 681, 654, 36, 36);
            Fill(g, "#E2CB91", 474, 531, 19, 19);
            Fill(g, "#E2CB91", 742, 708, 20, 20);
            Fill(g, "#E2CB91", 553, 846, 18, 18);
            Fill(g, "#E2CB91", 806, 965, 17, 17);
            FillPath(g, "#E4E9DF", p =>
            {
                p.AddPolygon(new[] { new PointF(0, 1092), new PointF(252, 1050), new PointF(507, 1098), new PointF(751, 1047), new PointF(1003, 1090), new PointF(1254, 1040), new PointF(1254, 1254), new PointF(0, 1254) });
            });
            Line(g, "#F3F3E8", 7, 194, 301, 194, 335);
            Line(g, "#F3F3E8", 7, 178, 318, 210, 318);
            Line(g, "#F3F3E8", 6, 1040, 512, 1040, 538);
            Line(g, "#F3F3E8", 6, 1027, 525, 1053, 525);
        });
    }

    public static void Generate(string outputDirectory)
    {
        Directory.CreateDirectory(outputDirectory);
        string[] names = {
            "bhg-classic.png", "bhg-halloween-mist.png", "bhg-veterans-bolt.png",
            "bhg-thanksgiving-autumn.png", "bhg-christmas-evergreen.png"
        };
        foreach (var name in names)
            if (File.Exists(Path.Combine(outputDirectory, name)))
                throw new IOException("Refusing to overwrite existing output: " + name);

        Classic(Path.Combine(outputDirectory, names[0]));
        Halloween(Path.Combine(outputDirectory, names[1]));
        Veterans(Path.Combine(outputDirectory, names[2]));
        Thanksgiving(Path.Combine(outputDirectory, names[3]));
        Christmas(Path.Combine(outputDirectory, names[4]));
    }
}
'@

$outputFullPath = [System.IO.Path]::GetFullPath($OutputDirectory)
if (-not (Test-Path -LiteralPath $outputFullPath -PathType Container)) {
    New-Item -ItemType Directory -Path $outputFullPath -Force | Out-Null
}

Add-Type -AssemblyName System.Drawing
Add-Type -TypeDefinition $artSource -Language CSharp -ReferencedAssemblies 'System.Drawing'
[BHGSeasonalArt]::Generate($outputFullPath)
Get-ChildItem -LiteralPath $outputFullPath -Filter 'bhg-*.png' | Get-FileHash -Algorithm SHA256
