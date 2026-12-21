# Using mokou-meme

mokou-meme finds the right reaction image while you are mid-conversation. Type what you want to say ("no", "smug", "I give up", a line from the meme), press **Enter**, and the best match is on your clipboard, ready to paste into Discord, a group chat or a forum.

This guide covers adding images, organizing them, describing them so they are easy to find, searching, and good habits. If mokou-meme is not running yet, start with [SETUP.md](SETUP.md).

## Contents

1. [The idea in one minute](#1-the-idea-in-one-minute)
2. [A tour of the page](#2-a-tour-of-the-page)
3. [Adding images](#3-adding-images)
4. [Sorting the Inbox](#4-sorting-the-inbox)
5. [Organizing with folders](#5-organizing-with-folders)
6. [Describing images: tags, titles and notes](#6-describing-images-tags-titles-and-notes)
7. [AI tagging](#7-ai-tagging)
8. [Searching](#8-searching)
9. [Using a reaction](#9-using-a-reaction)
10. [Editing many images at once](#10-editing-many-images-at-once)
11. [Sensitive images](#11-sensitive-images)
12. [Deleting images](#12-deleting-images)
13. [Backups and moving to another machine](#13-backups-and-moving-to-another-machine)
14. [Good practice](#14-good-practice)
15. [Keyboard shortcuts](#15-keyboard-shortcuts)

---

## 1. The idea in one minute

- **Your images live in ordinary folders** (the *library*). You can manage them with any file manager, and mokou-meme notices changes by itself.
- **Folders are categories.** An image in `reactions/angry` is found by searching "angry" or "reactions".
- **Everything else mokou-meme knows** about an image (your tags, notes, AI descriptions, translations) is stored separately and tied to the image's content, not its location. Moving or renaming an image never loses anything.
- **Search looks at everything at once:** the words in the image's text and translations, your tags, folder names, the AI's description, and (with the AI) the meaning of what you typed. Typos are fine.
- **It learns from you.** When you copy an image after searching "nope", that image ranks first the next time you search "nope".

---

## 2. A tour of the page

| Part | What it does |
| --- | --- |
| **Search box** (top) | Results update as you type. Enter copies the top result. |
| **Search type** menu | *All signals* (default), *Exact words*, *Typo-tolerant* or *Meaning only*. See [Searching](#8-searching). |
| **Sort** menu | Best match, newest or oldest added, file name, most or recently used, pool order, or shuffle. |
| **Inbox** | New images waiting to be sorted. The number shows how many. |
| **Task indicator** (next to Inbox, only while something runs) | Progress of downloads and AI tagging. Click it for details, the log, and Cancel. |
| **Jobs** | Start downloads, AI tagging, search-vector updates and rescans; check the AI connection. |
| **Upload** | Add images from your device. |
| **Blur sensitive** | Blur images rated above "general" until you click them. |
| **☀ / ☾** | Light or dark theme. |
| **Folders** (left) | Your folder tree with image counts. Click a folder to show only its images. |
| **Filters** (left) | Favourites, recently used, images with translation notes, images not tagged yet, sensitive images, trash. |
| **Image grid** | Scroll to load more. Each image has a **copy** button (clipboard icon) and a **download** button in its top-right corner. Click an image to open its details. |

On a phone, the Folders and Filters lists start collapsed above the grid; tap their headings to open them.

---

## 3. Adding images

mokou-meme shows PNG, JPEG, GIF and WebP images. Videos are not supported.

### Copy files into the library folder

The simplest way: copy images into the library folder with your file manager (`MOKOU_LIBRARY_PATH` with Docker, `library` inside your data folder without Docker). Put them straight into a category folder if you already know where they belong. They appear within a few seconds, and at most 2 minutes later on network shares.

### Upload from the page

- Press **Upload** in the header and pick one or more images, or
- drag images from your desktop onto the page, or
- copy an image anywhere and press **Ctrl+V** (**⌘V** on a Mac) on the page.

Uploads go to the **Inbox** (the `_inbox` folder). If an identical image is already in the library, it is not added twice.

### Download from Danbooru

mokou-meme can download a whole Danbooru pool or tag search, including each post's translation notes, artist comments and tags.

1. Find a pool or search on [danbooru.donmai.us](https://danbooru.donmai.us/). A pool's number is in its address: `https://danbooru.donmai.us/pools/11667` is pool **11667**.
2. Open **Jobs** → **Download from Danbooru**.
3. Fill in one or both fields:
   - **Pool ID:** for example `11667`.
   - **Extra tags:** a Danbooru tag search, for example `translated` (with a pool: only its translated posts) or `smug rating:general` (without a pool, set Pool ID to `0`).
4. Press **Start**. Downloads go to the Inbox.

Downloads run at one request per second, as Danbooru asks. A pool of 1,000 images takes about 20 to 40 minutes. Running the same download again later only fetches new posts and changed notes. Danbooru asks programs to identify themselves, so set your Danbooru user ID first (`MOKOU_DANBOORU_USER_ID` or `user_id` under `[danbooru]`).

From a terminal: `mokou-meme scrape --pool 11667` or `mokou-meme scrape --pool 0 --tags "smug translated"` (Docker: put `docker compose exec mokou-meme` in front).

---

## 4. Sorting the Inbox

**Inbox** shows one new image at a time, large, with its translation and a row of numbered folder buttons.

- Press **1** to **9** to move the image to that folder. The next image appears immediately.
- To add tags while sorting, type them in "Add tags" first.
- Type a different folder in "Other folder…" and press **Move**. New folders are created as needed.
- Press **s** to skip an image, or **t** to send it to the trash.

The number buttons show your nine biggest folders. To choose them yourself, list them in `mokou.toml`:

```toml
[inbox]
pinned = ["no", "yes", "smug", "angry", "sad/crying", "laughing", "confused", "thanks", "misc"]
```

You do not have to empty the Inbox: images there are fully searchable. Sorting just makes browsing and folder filters more useful.

---

## 5. Organizing with folders

Folders are the main way to organize. Every folder level becomes a searchable tag, and each folder is a one-click filter in the sidebar.

### Moving images

- **In mokou-meme:** open an image, type a folder in the **Folder** box (for example `reactions/angry`) and press **Move**. To move many at once, see [Editing many images at once](#10-editing-many-images-at-once).
- **In your file manager:** just move the files. mokou-meme picks up the change by itself, and nothing is lost.

### A structure that works well

Organize by **what the reaction means**, not where the image came from. When you are looking for a reply, you know the feeling, not the source.

```
library/
  yes/                 agreement, approval, thumbs up
  no/                  refusal, disapproval
  laughing/
  smug/
  angry/
    rage/
  sad/
    crying/
  shocked/
  confused/
  thinking/
  thanks/
  greetings/
  misc/
```

Keep it to one or two levels and about 10 to 30 top-level folders. If you want to keep a source together (a whole Danbooru pool, a sticker pack), use tags for that instead (`tag:mokou`). Folders should answer "what does this say?".

### Folders with the same name

Two folders can share a name in different places, such as `work/funny` and `home/funny`. Searching `in:funny` shows both; `in:/work/funny` shows only one. The sidebar marks such folders with their full path.

### System folders

Folders whose names start with `_` belong to mokou-meme and never become tags:

| Folder | Purpose |
| --- | --- |
| `_inbox` | New uploads and downloads. |
| `_trash` | Deleted images (see [Deleting images](#12-deleting-images)). |

---

## 6. Describing images: tags, titles and notes

Open an image to see and edit what mokou-meme knows about it. Tags appear in groups, by where they came from:

| Group | Comes from | Look | Removing it |
| --- | --- | --- | --- |
| **Folder** | The image's folders | Amber, with a folder icon | Move the image instead |
| **Yours** | You | Blue | × removes it |
| **AI feel / AI words** | The AI | Dashed outline | × hides it; a re-run of the AI will not bring it back |
| **Danbooru** | The source post | Small, grey | × hides it |
| **Hidden** | Tags you removed from the AI or Danbooru | Struck through | Click to bring it back |

Click any tag to search for it.

### Your tags

Add tags with the box under the tag list. Separate several with commas: `nope, refusal, absolutely not`. Tags are not case-sensitive, and `middle_finger` and `middle finger` are the same tag.

Your tags count most in search. Add the words **you** would type when you want this image.

### Title and notes

Under **Your title and notes**:

- **Title:** a short line shown under the thumbnail. Useful for images without text, such as `cat staring in disbelief`.
- **Notes:** context in your own words: what the meme means, where it is from, when you use it. Notes are searchable, and the AI treats them as fact when it describes the image. Write notes before AI tagging, or re-run the AI afterwards.

### Translation notes

Images downloaded from Danbooru often come with translation notes:

- **On the image**, translated areas are outlined. Point at a box (or tap it on a phone) to read that note in full below the image; ‹ › step through the notes and × closes it. The "Show translation boxes" checkbox hides the outlines.
- **In the Translation notes panel**, all notes are shown in full: what the text says, and the translator's explanation in grey underneath.

What an image *says* counts strongly in search, so typing a line from a translated meme finds it. Translator explanations count a little, so searching a name mentioned only in an explanation still works.

---

## 7. AI tagging

When the AI is connected (see [SETUP.md](SETUP.md#connecting-the-ai-all-paths)), it writes for each image:

- a one-line **description** of the picture;
- the **text** in the image, and its English translation;
- **what it means** and what it references;
- 3 to 8 **emotions** (from a fixed list such as smug, refusal or approval);
- 3 to 8 **"use when"** situations ("when someone states the obvious");
- 8 to 25 **keywords** people might type.

### Running it

- **All new images:** Jobs → AI tagging → Start. Images that already have AI tags are skipped.
- **Only some images:** type a search in "Only images matching", for example `in:_inbox` or `in:/reactions/smug`.
- **One image:** open it and press **Run AI now** (or **Re-run AI**).
- **A selection:** select images in the grid and press **AI tag** in the selection bar.

Progress shows in the task indicator next to Inbox; the page refreshes when it finishes. After tagging, search vectors are updated automatically, so meaning search includes the new images.

### Good to know

- **AI tags can be wrong.** Hide wrong tags with ×; they stay hidden after re-runs. Your own tags, title and notes are never changed by the AI.
- **Better input gives better tags.** The AI reads the translation notes, your notes, your tags and the folder name. A one-line note like "used when someone asks a dumb question" improves the result a lot. Re-run the AI after writing it.
- **Re-running everything:** Jobs → AI tagging → tick "Re-tag everything selected". "Also re-tag images tagged by an older prompt" only redoes images tagged by an older version of mokou-meme.
- If an image fails, the reason is shown on its page, and the full model output is saved in `cache/ai-debug/` in the data folder.

---

## 8. Searching

Results appear as you type. With nothing typed, you browse everything, sorted by the Sort menu; click a folder in the sidebar to browse just that folder.

### What you can type

| You type | It finds |
| --- | --- |
| `stop right there` | Images matching these words. Images where the words appear in this order, in the image's text, rank highest. |
| `"stop right there"` | Only images with this exact phrase. |
| `smgu` | Typos are fine: this finds "smug". Allowed: 1 wrong letter in words of 4 to 7 letters, 2 in longer words. |
| `-sad` | Leaves out images that mention "sad". |
| `in:angry` | Images in any folder named "angry", at any depth, including its subfolders. |
| `in:/work/funny` | Images in exactly this folder (and its subfolders). Starting with `/` means "from the top of the library". |
| `in:"two words"` | Folder names with spaces need quotes. |
| `tag:smug` | Images with the tag "smug" from any source: yours, the AI's, Danbooru's or a folder's. |
| `char:mokou` | Images showing a Danbooru character whose name contains "mokou". |
| `has:notes` | Images with translation notes. Also `has:ai`, `has:tags` (your tags), `has:fav`. |
| `is:untagged` | Images with neither your tags nor AI tags. Also `is:fav`, `is:used`, `is:sensitive`, `is:safe`, `is:inbox`, `is:trash`. |
| `rating:s` | Danbooru rating: `g` general, `s` sensitive, `q` questionable, `e` explicit. Several: `rating:q,e`. |
| `ext:gif` | File type: `gif`, `png`, `jpg`, `webp`. |
| `name:4211` | File name contains "4211". |
| `pool:11667`, `post:4211218` | From this Danbooru pool or post. |

Combine freely: `smug in:mokou -rating:e`. Put `-` before any filter to reverse it: `-in:_inbox`.

### Search types

| Type | Uses | Good for |
| --- | --- | --- |
| **All signals** (default) | Exact words, typo-tolerant matches and meaning. | Almost everything. |
| **Exact words** | Only words as typed (and their word forms: "crying" finds "cry"). | Precise searches, checking what is tagged. |
| **Typo-tolerant** | Exact plus typo and prefix matches. No AI needed. | When the AI server is off. |
| **Meaning only** | Only the AI's understanding of what you typed. | Describing a situation: "when someone is confidently wrong". Needs the AI. |

### Tips

- Search for **what you want to say**, not what the picture shows: `no`, `that's what I said`, `deal with it`.
- For translated memes, a few words of the line itself are usually enough.
- Clicking a folder in the sidebar keeps your search words and limits them to that folder. Remove a filter with the × on its chip above the results.

---

## 9. Using a reaction

| To… | Do this |
| --- | --- |
| Copy the best match | Press **Enter** in the search box. |
| Copy any image | Click its clipboard button (top-right corner of the thumbnail), or open it and press **Copy**. |
| Download | Click its download button (under the copy button), or open it and press **Download**. |
| Share from a phone | Open the image and press **Share** (shown on phones over HTTPS). |
| Mark a favourite | Open the image and press **☆ Favourite**. Find favourites under Filters → Favourites. |

**Copying needs HTTPS** on any device other than the server itself. Without it, Copy opens the image in a new tab, where you can copy it with a long-press or right-click. See [SETUP.md, HTTPS](SETUP.md#https-so-copy-works-on-every-device). Animated GIFs are copied as a still picture (browsers cannot copy animations); use Download to keep the animation.

**mokou-meme learns from what you copy.** Each copy is remembered together with what you searched. Next time, the same or similar searches put that image first. With nothing typed, the page shows a **Recently used** row at the top.

---

## 10. Editing many images at once

1. Hover over an image and tick the box in its top-left corner, or press **x** on a focused image. Hold **Shift** while ticking to select everything between two images. **Select all shown** selects the whole page of results.
2. A selection bar appears at the top:

| Button | Does |
| --- | --- |
| **Add tags** / **Remove tags** | Type tags in the box first (comma-separated). Removing an AI or Danbooru tag hides it. |
| **Move** | Type a folder in the second box first, for example `reactions/smug`. |
| **★** | Mark as favourites. |
| **AI tag** | Run the AI on the selected images. |
| **Trash** | Move to the trash. |
| **Clear** | Unselect everything. |

A handy pattern is to search, then Select all shown, then tag or move them all. For example, search `has:notes "martial ethics"` and move all results to `misc/ma-baoguo`.

---

## 11. Sensitive images

Images from Danbooru carry a rating: general, sensitive, questionable or explicit. Images you add yourself count as general.

- With **Blur sensitive** ticked (the default), non-general images appear blurred in results and on their page. The first click reveals one image; the next click opens it.
- Untick **Blur sensitive** to show everything unblurred in this browser. The choice is remembered per browser.
- Filter them with Filters → Sensitive (`is:sensitive`) or leave them out with `is:safe`.

The server-wide default is `MOKOU_HIDE_SENSITIVE` / `hide_sensitive`.

---

## 12. Deleting images

**Trash** (on an image's page, in the selection bar, or **t** in the Inbox) moves images into the `_trash` folder. Trashed images are hidden from search and browsing. See them with Filters → Trash, and restore them by moving them to any other folder.

To delete permanently, delete the files from `_trash` with your file manager. mokou-meme never deletes image files itself.

---

## 13. Backups and moving to another machine

Back up these two things:

| What | Where | Why |
| --- | --- | --- |
| **Your images** | The library folder | Obviously. |
| **The data folder** | `MOKOU_DATA_DIR` (Docker) or your `--root` folder | `mokou.toml` (settings), `meta/` (all tags, notes, AI results, translations), `history/` (what you copied for which search), `tls/` (your HTTPS certificate). |

The `cache` folder inside it can be skipped: it is rebuilt automatically. `meta/` and `history/` are plain text files, so any sync tool or Git works for them.

**Moving to another machine**, or from a desktop install to Docker: copy the whole data folder (and the library, if it is elsewhere) to the new place, and point the new setup at it. With Docker, set `MOKOU_DATA_DIR` to the copied folder; settings from `.env` take priority over the copied `mokou.toml`.

**If an image changes** (re-saved, cropped, converted), mokou-meme sees it as a new image, because images are identified by their content. For images downloaded from Danbooru, Jobs → **Rescan** re-attaches the old information automatically if the file still has its original name (`danbooru-<post number>.…`).

---

## 14. Good practice

- **Organize by meaning.** Folder names are the reactions themselves: `no`, `smug`, `thanks`, not `anime` or `2024`.
- **Tag what you would type.** If you would search "bruh" for an image, tag it `bruh`, even if the AI did not think of it.
- **Give text-free images a title.** A picture with no caption is only found through tags, title, notes or the AI. A title like `disappointed cat` fixes that.
- **Write a note for in-jokes and references.** One sentence of context makes both search and the AI much better.
- **Keep the Inbox moving.** A few minutes with the number keys after each batch keeps folders useful.
- **Hide wrong AI tags** when you notice them; it takes one click, and they stay hidden.
- **Use the copy button or Enter**, rather than saving images some other way. Copies teach mokou-meme what you mean by each search.
- **Do not edit image files in place** if you can avoid it. Edited files count as new images and start without tags.
- **Keep it on your network.** mokou-meme has no user accounts. On a trusted home network that is fine; if you must expose it to the internet, put it behind a VPN (such as Tailscale) rather than opening a port, or at least set a password (`MOKOU_BASIC_AUTH_USER` / `MOKOU_BASIC_AUTH_PASS`).
- **Respect the artists.** Many reaction images are someone's art. Each image's page credits the artist and links its source when known. Keep your library private rather than running a public mirror.

---

## 15. Keyboard shortcuts

| Where | Key | Does |
| --- | --- | --- |
| Anywhere | **/** | Jump to the search box |
| Search box | **Enter** | Copy the top result |
| Search box | **↓** | Move into the results |
| Results | **← → ↑ ↓** | Move between images |
| Results | **Enter** or **c** | Copy the highlighted image |
| Results | **o** | Open the highlighted image |
| Results | **x** | Select or unselect the highlighted image |
| Results | **Esc** | Clear the selection |
| Image page | **c** | Copy |
| Image page | **Esc** | Close |
| Inbox | **1** to **9** | Move to that folder |
| Inbox | **s** | Skip |
| Inbox | **t** | Trash |
| Anywhere | **Ctrl+V** / **⌘V** | Upload an image from the clipboard |
