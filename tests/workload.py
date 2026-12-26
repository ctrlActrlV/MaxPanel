"""Generate site-owned WordPress content and run backups during mixed traffic."""
from pathlib import Path
import subprocess
import time

import capacity
from lab_api import api, file, job, site
import load_sites

PLUGIN = b"""<?php
defined('ABSPATH') || exit;
add_action('wp_head', function () {
    $posts = get_posts(['posts_per_page' => 5, 'orderby' => 'ID', 'order' => 'DESC']);
    if (count($posts) === 5) {
        echo '<meta name="sample-latest" content="' . esc_attr($posts[0]->post_title) . '">';
    }
});
"""
SEED = b"""<?php
define('DISABLE_WP_CRON', true);
$_SERVER['HTTP_HOST'] = 'wordpress.example.test';
$_SERVER['REQUEST_URI'] = '/';
require 'wp-load.php';
for ($i = 1; $i <= 160; ++$i) {
    $id = wp_insert_post([
        'post_title' => 'Garden journal ' . $i,
        'post_content' => str_repeat('<p>Planting notes for bed ' . $i .
            '. The seedlings have two new leaves. Watered in the morning and added mulch.</p>', 48),
        'post_status' => 'publish',
        'post_author' => 1,
    ], true);
    if (is_wp_error($id) || !$id) exit(1);
    update_post_meta($id, 'bed_number', $i);
}
echo $id;
"""


def exercise(seconds, wp, root, sql):
    assert 30 <= seconds <= 900 and capacity.ENABLED
    assert root == Path("/srv/maxpanel") / wp / "public" and root.owner() == wp
    runtime = api("hosting/details?id=" + wp)["site"]["runtime"]
    with capacity.measure("seed-content"):
        if not (root / "wp-content/mu-plugins").exists():
            file(wp, "mkdir", "wp-content/mu-plugins", {})
        file(wp, "upload", "wp-content/mu-plugins/latest.php", PLUGIN)
        last = int(subprocess.check_output(["/usr/bin/php" + runtime, "-d", "memory_limit=96M"],
                   input=SEED, cwd=root, user=wp, group=wp, extra_groups=[], timeout=120,
                   env={"HOME": str(root), "PATH": "/usr/bin:/bin"}))
    marker = b'content="Garden journal 160"'
    site("wordpress.example.test", marker)
    pages = [("/", marker), ("/?p=" + str(last), marker), ("/?s=Garden", marker)]
    print("PASS 160 posts, post metadata and recent posts plugin", flush=True)

    def maintenance(start, duration):
        for offset in range(10, duration - 10, 60):
            time.sleep(max(0, start + offset - time.monotonic()))
            sql("UPDATE sample SET n=n+1")
            before = set(api("hosting/details?id=" + wp)["backups"])
            job("backup", id=wp)
            snapshots = set(api("hosting/details?id=" + wp)["backups"]) - before
            snapshot, = snapshots
            assert api("metrics")["panel_rss"] > 0
            saved.append(snapshot)

    saved = []
    with capacity.measure("mixed-workload"):
        load_sites.exercise(seconds, pages=pages, maintenance=maintenance)
    assert saved and int(sql("SELECT n FROM sample")) == 789 + len(saved)
    file(wp, "remove", "wp-content/mu-plugins/latest.php", {})
    with capacity.measure("content-restore"):
        job("restore", id=wp, backup=saved[-1], confirm="wordpress.example.test")
        site("wordpress.example.test", marker)
    print("PASS", len(saved), "online backups, SQL updates and final WordPress restore", flush=True)
