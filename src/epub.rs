//! EPUB 3 writing. The archive is built in memory and handed to the caller,
//! which writes it where the export flow chooses.

use std::io::{Cursor, Write};

use zip::write::SimpleFileOptions;

use crate::model::{Chapter, ExportSettings};
use crate::parse::{chapter_html, safe_file_name, trim_paragraph, xml_escaped};

/// Write the book as an EPUB 3 archive.
pub fn build_epub(settings: &ExportSettings, chapters: &[Chapter]) -> Result<Vec<u8>, String> {
    let mut archive = zip::ZipWriter::new(Cursor::new(Vec::new()));

    // The mimetype entry must come first and stay uncompressed.
    let stored = SimpleFileOptions::default().compression_method(zip::CompressionMethod::Stored);
    archive
        .start_file("mimetype", stored)
        .map_err(|e| e.to_string())?;
    archive
        .write_all(b"application/epub+zip")
        .map_err(|e| e.to_string())?;

    let files = [
        (
            "META-INF/container.xml",
            r#"<?xml version="1.0" encoding="UTF-8"?>
<container version="1.0" xmlns="urn:oasis:names:tc:opendocument:xmlns:container">
  <rootfiles>
    <rootfile full-path="OEBPS/content.opf" media-type="application/oebps-package+xml"/>
  </rootfiles>
</container>"#
                .to_string(),
        ),
        ("OEBPS/stylesheet.css", stylesheet(settings)),
        (
            "OEBPS/title.xhtml",
            xhtml_document(&settings.title, &title_page(settings)),
        ),
        (
            "OEBPS/nav.xhtml",
            xhtml_document("目录", &navigation(chapters)),
        ),
        ("OEBPS/content.opf", package_document(settings, chapters)),
    ];
    for (name, body) in &files {
        write_file(&mut archive, name, body.as_bytes())?;
    }

    if !settings.cover_image.is_empty() {
        write_file(
            &mut archive,
            &format!("OEBPS/{}", cover_file_name(settings)),
            &settings.cover_image,
        )?;
    }

    for chapter in chapters {
        let body = format!(
            "<h2>{}</h2>\n{}",
            xml_escaped(&chapter.title),
            chapter_html(chapter)
        );
        write_file(
            &mut archive,
            &format!("OEBPS/{}", chapter_file_name(chapter.order)),
            xhtml_document(&chapter.title, &body).as_bytes(),
        )?;
    }

    let cursor = archive.finish().map_err(|e| e.to_string())?;
    Ok(cursor.into_inner())
}

fn write_file<W: Write + std::io::Seek>(
    archive: &mut zip::ZipWriter<W>,
    name: &str,
    body: &[u8],
) -> Result<(), String> {
    archive
        .start_file(name, SimpleFileOptions::default())
        .map_err(|e| e.to_string())?;
    archive.write_all(body).map_err(|e| e.to_string())
}

fn stylesheet(settings: &ExportSettings) -> String {
    format!(
        r#"body {{ font-family: {}; line-height: 1.8; margin: 5%; }}
h1, h2 {{ line-height: 1.3; }}
p {{ margin: 0 0 1em; text-indent: 2em; }}
nav ol {{ padding-left: 1.2em; }}
a {{ color: inherit; text-decoration: none; }}
.meta {{ color: #666666; margin-bottom: 1.5em; }}
.title-page {{ text-align: center; }}
.title-page h1, .title-page .meta {{ text-indent: 0; }}
.cover-image {{ display: block; max-width: min(100%, 28rem); max-height: 70vh; margin: 0 auto 2rem; border-radius: 0.75rem; }}
"#,
        settings.body_font.css_family()
    )
}

fn title_page(settings: &ExportSettings) -> String {
    let mut out = String::from(r#"<section class="title-page">"#);
    if !settings.cover_image.is_empty() {
        out.push_str(&format!(
            r#"<img class="cover-image" src="{}" alt="{} 封面"/>"#,
            xml_escaped(&cover_file_name(settings)),
            xml_escaped(&settings.title)
        ));
    }
    out.push_str(&format!("<h1>{}</h1>", xml_escaped(&settings.title)));
    out.push_str(&format!(
        r#"<p class="meta">作者：{}</p>"#,
        xml_escaped(&settings.author)
    ));
    if settings.show_source {
        out.push_str(&format!(
            r#"<p class="meta">来源：{}</p>"#,
            xml_escaped(&settings.source_url)
        ));
    }
    for paragraph in settings
        .front_text
        .replace("\r\n", "\n")
        .split("\n\n")
        .map(trim_paragraph)
        .filter(|p| !p.is_empty())
    {
        out.push_str(&format!("<p>{}</p>", xml_escaped(paragraph)));
    }
    out.push_str("</section>");
    out
}

fn navigation(chapters: &[Chapter]) -> String {
    let mut out = String::from(
        r#"<nav epub:type="toc" id="toc"><h2>目录</h2><ol><li><a href="title.xhtml">封面页</a></li>"#,
    );
    for chapter in chapters {
        out.push_str(&format!(
            r#"<li><a href="{}">{}</a></li>"#,
            chapter_file_name(chapter.order),
            xml_escaped(&chapter.title)
        ));
    }
    out.push_str("</ol></nav>");
    out
}

fn package_document(settings: &ExportSettings, chapters: &[Chapter]) -> String {
    let mut manifest = vec![
        r#"<item id="nav" href="nav.xhtml" media-type="application/xhtml+xml" properties="nav"/>"#
            .to_string(),
        r#"<item id="style" href="stylesheet.css" media-type="text/css"/>"#.to_string(),
        r#"<item id="title" href="title.xhtml" media-type="application/xhtml+xml"/>"#.to_string(),
    ];
    if !settings.cover_image.is_empty() {
        manifest.push(format!(
            r#"<item id="cover-image" href="{}" media-type="{}" properties="cover-image"/>"#,
            xml_escaped(&cover_file_name(settings)),
            xml_escaped(&settings.cover_type)
        ));
    }
    // The manifest id is the chapter's position in the spine, not its order
    // number: a book with a skipped chapter can hold two chapters whose order
    // collides, and a duplicate id is an invalid EPUB.
    let mut spine = vec![r#"<itemref idref="title"/>"#.to_string()];
    for (i, chapter) in chapters.iter().enumerate() {
        manifest.push(format!(
            r#"<item id="chapter-{}" href="{}" media-type="application/xhtml+xml"/>"#,
            i + 1,
            chapter_file_name(chapter.order)
        ));
        spine.push(format!(r#"<itemref idref="chapter-{}"/>"#, i + 1));
    }

    let modified = chrono::Utc::now().format("%Y-%m-%dT%H:%M:%SZ");
    let mut out = String::new();
    out.push_str("<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n");
    out.push_str("<package version=\"3.0\" xmlns=\"http://www.idpf.org/2007/opf\" unique-identifier=\"book-id\" xml:lang=\"zh-CN\">\n");
    out.push_str("  <metadata xmlns:dc=\"http://purl.org/dc/elements/1.1/\">\n");
    out.push_str(&format!(
        "    <dc:identifier id=\"book-id\">urn:uuid:{}</dc:identifier>\n",
        uuid::Uuid::new_v4()
    ));
    out.push_str(&format!(
        "    <dc:title>{}</dc:title>\n",
        xml_escaped(&settings.title)
    ));
    out.push_str(&format!(
        "    <dc:creator>{}</dc:creator>\n",
        xml_escaped(&settings.author)
    ));
    out.push_str("    <dc:language>zh-CN</dc:language>\n");
    if !settings.cover_image.is_empty() {
        out.push_str("    <meta name=\"cover\" content=\"cover-image\"/>\n");
    }
    out.push_str(&format!(
        "    <meta property=\"dcterms:modified\">{modified}</meta>\n"
    ));
    out.push_str("  </metadata>\n");
    out.push_str("  <manifest>\n    ");
    out.push_str(&manifest.join("\n    "));
    out.push_str("\n  </manifest>\n");
    out.push_str("  <spine>\n    ");
    out.push_str(&spine.join("\n    "));
    out.push_str("\n  </spine>\n");
    out.push_str("</package>");
    out
}

fn xhtml_document(title: &str, body: &str) -> String {
    format!(
        r#"<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE html>
<html xmlns="http://www.w3.org/1999/xhtml" xmlns:epub="http://www.idpf.org/2007/ops" lang="zh-CN" xml:lang="zh-CN">
  <head>
    <title>{}</title>
    <link rel="stylesheet" type="text/css" href="stylesheet.css"/>
  </head>
  <body>
    {}
  </body>
</html>"#,
        xml_escaped(title),
        body
    )
}

pub fn chapter_file_name(order: usize) -> String {
    format!("chapter-{order:03}.xhtml")
}

fn cover_file_name(settings: &ExportSettings) -> String {
    let ext = trim_paragraph(&settings.cover_ext);
    if ext.is_empty() {
        "cover.png".to_string()
    } else {
        format!("cover.{ext}")
    }
}

/// The name the save dialog proposes.
pub fn export_file_name(title: &str, exported: usize, total: usize) -> String {
    let name = safe_file_name(title, "JustNovel");
    if exported >= total {
        format!("{name}.epub")
    } else {
        format!("{name}-partial-{exported}-of-{total}.epub")
    }
}

/// Name the media type and extension of a cover image.
pub fn cover_type_for(path: &std::path::Path) -> (&'static str, &'static str) {
    match path
        .extension()
        .and_then(|e| e.to_str())
        .map(str::to_lowercase)
        .as_deref()
    {
        Some("jpg") | Some("jpeg") => ("image/jpeg", "jpg"),
        Some("webp") => ("image/webp", "webp"),
        _ => ("image/png", "png"),
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::model::FontPreset;

    fn chapters(count: usize) -> Vec<Chapter> {
        (1..=count)
            .map(|order| Chapter {
                title: format!("第 {order} 章"),
                plain_text: "第一段。\n\n第二段。".to_string(),
                order,
            })
            .collect()
    }

    #[test]
    fn mimetype_is_first_and_stored() {
        let settings = ExportSettings {
            title: "测试书".into(),
            author: "作者".into(),
            ..ExportSettings::default()
        };
        let bytes = build_epub(&settings, &chapters(2)).unwrap();
        let mut archive = zip::ZipArchive::new(Cursor::new(bytes)).unwrap();
        let names: Vec<String> = (0..archive.len())
            .map(|i| archive.by_index(i).unwrap().name().unwrap().to_string())
            .collect();
        assert_eq!(names.first().map(String::as_str), Some("mimetype"));
        let first = archive.by_index(0).unwrap();
        assert_eq!(first.compression(), zip::CompressionMethod::Stored);
        assert!(names.contains(&"OEBPS/chapter-001.xhtml".to_string()));
        assert!(names.contains(&"OEBPS/content.opf".to_string()));
    }

    #[test]
    fn skipped_chapters_do_not_collide_in_the_manifest() {
        let settings = ExportSettings {
            title: "测试".into(),
            body_font: FontPreset::Songti,
            ..ExportSettings::default()
        };
        let mut content = chapters(3);
        content.remove(1);
        let bytes = build_epub(&settings, &content).unwrap();
        let mut archive = zip::ZipArchive::new(Cursor::new(bytes)).unwrap();
        let mut opf = String::new();
        std::io::Read::read_to_string(&mut archive.by_name("OEBPS/content.opf").unwrap(), &mut opf)
            .unwrap();
        assert!(opf.contains(r#"id="chapter-1""#));
        assert!(opf.contains(r#"id="chapter-2""#));
        assert!(!opf.contains(r#"id="chapter-3""#));
    }
}
