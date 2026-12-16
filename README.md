# ssg

Your website is the `site/` folder. Every file in it ends up at the same path.

```
site/
  index.html          /index.html
  posts/hello.md      /posts/hello.html
  css/style.css       /css/style.css
layouts/
  base.html           frames that pages go inside
```

```
ssg                   build into .website
ssg serve             build, serve on localhost:8080, and reload on changes
ssg serve :3000       the same, on another port
```

## Files

- **`.md`** becomes HTML. It has to name a layout.
- **`.html`** is a page you write yourself. A layout is optional.
- **Anything else** is copied as is.

## Front matter

A page starts with its details, between two `---` lines. `layout` picks a file in `layouts/`. The rest is up to you.

```
---
layout: base.html
title: Hello
date: 2026-12-15
---

# Hello
```

## Layouts

A layout is the frame around a page. It gets everything in the page's front matter, its `url`, and the page itself as `content`:

```html
<!DOCTYPE html>
<title>{{ .title }}</title>
<main>{{ .content }}</main>
```

Layouts can build on each other. Mark the parts that may change with `{% block main %}...{% endblock %}`, then start another layout with `{% extends "base.html" %}` and fill in only those blocks.

## Templates

`{{ }}` prints something and `{% %}` does something. Both work in layouts, `.html` pages and `.md` pages.

```html
{% for post in pages("posts") %}
  <a href="{{ post.url }}">{{ post.title }}</a>
  {% if post.date %}{{ post.date|date:"2 January 2006" }}{% endif %}
{% empty %}
  No posts yet.
{% endfor %}
```

In `.md` pages, templates run before Markdown, so they can print Markdown:

```
{% for post in pages("posts") %}
- [{{ post.title }}]({{ post.url }})
{% endfor %}
```

They also run inside code blocks. To show `{{ }}` there, use `verbatim`.

- **`pages("posts")`** is the front matter of every page in that folder, newest `date` first.
- **`|date:"2 January 2006"`** formats a date. Write that exact day the way you want yours to look.
- **`|json`** puts a value inside a `<script>`, as in `const title = {{ title|json }};`.
- **`{% include "nav.html" %}`** inserts another file from `layouts/`.
- **`{# comment #}`** is left out of the page.
- **`{% verbatim %}...{% endverbatim %}`** shows `{{ }}` as ordinary text.

The syntax is Django's, and close to Jinja and Liquid. The library is [pongo2](https://github.com/flosch/pongo2), which has [many more filters](https://docs.djangoproject.com/en/stable/ref/templates/builtins/#built-in-filter-reference).
