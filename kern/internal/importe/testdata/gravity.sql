-- Vorlage für gravity.db: das Schema von Pi-hole 6, danach wie in FTL
-- (src/zip/teleporter.c) je Tabelle "CREATE TABLE … AS SELECT" in eine neue
-- Datei. Mit SQLite und 512 Byte Seitengröße gebaut, dazu 400 Zeilen
-- viele1.example bis viele400.example und ein 3000 Zeichen langer Kommentar.
CREATE TABLE "group"(id INTEGER PRIMARY KEY AUTOINCREMENT, enabled BOOLEAN NOT NULL DEFAULT 1, name TEXT UNIQUE NOT NULL, date_added INTEGER, date_modified INTEGER, description TEXT);
CREATE TABLE domainlist(id INTEGER PRIMARY KEY AUTOINCREMENT, type INTEGER NOT NULL DEFAULT 0, domain TEXT NOT NULL, enabled BOOLEAN NOT NULL DEFAULT 1, date_added INTEGER NOT NULL DEFAULT (cast(strftime('%s','now') as int)), date_modified INTEGER, comment TEXT, UNIQUE(domain, type));
CREATE TABLE adlist(id INTEGER PRIMARY KEY AUTOINCREMENT, address TEXT NOT NULL, enabled BOOLEAN NOT NULL DEFAULT 1, date_added INTEGER, date_modified INTEGER, comment TEXT, date_updated INTEGER, number INTEGER NOT NULL DEFAULT 0, invalid_domains INTEGER NOT NULL DEFAULT 0, status INTEGER NOT NULL DEFAULT 0, abp_entries INTEGER NOT NULL DEFAULT 0, type INTEGER NOT NULL DEFAULT 0, UNIQUE(address, type));
CREATE TABLE adlist_by_group(adlist_id INTEGER NOT NULL, group_id INTEGER NOT NULL, PRIMARY KEY(adlist_id, group_id)) WITHOUT ROWID;
CREATE TABLE domainlist_by_group(domainlist_id INTEGER NOT NULL, group_id INTEGER NOT NULL, PRIMARY KEY(domainlist_id, group_id)) WITHOUT ROWID;
CREATE TABLE client(id INTEGER PRIMARY KEY AUTOINCREMENT, ip TEXT NOT NULL UNIQUE, date_added INTEGER, date_modified INTEGER, comment TEXT);
CREATE TABLE client_by_group(client_id INTEGER NOT NULL, group_id INTEGER NOT NULL, PRIMARY KEY(client_id, group_id)) WITHOUT ROWID;
INSERT INTO "group"(id,enabled,name,description) VALUES (0,1,'Default','The default group'),(1,1,'Kinder',NULL),(2,0,'Alt',NULL),(3,1,'Büro','Umlaute');
INSERT INTO adlist(id,address,enabled,comment,type) VALUES (1,'https://raw.githubusercontent.com/StevenBlack/hosts/master/hosts',1,'Migrated from /etc/pihole/adlists.list',0),(2,'http://listen.example/a.txt',1,'nur http',0),(3,'https://listen.example/kinder.txt',1,'Für Kinder',0),(4,'https://listen.example/alt.txt',1,'Alte Gruppe',0),(5,'https://listen.example/erlaubt.txt',1,'Ausnahmen',1),(6,'https://listen.example/ohne.txt',1,'Ohne Gruppe',0),(7,'file:///etc/pihole/lokal.txt',1,'lokal',0);
INSERT INTO adlist_by_group VALUES (1,0),(1,1),(2,0),(3,1),(4,2),(5,0),(7,0);
INSERT INTO domainlist(id,type,domain,enabled,comment) VALUES (1,0,'gut.example',1,NULL),(2,1,'boese.example',1,'xxx…'),(3,3,'(\.|^)werbung\.example$',1,NULL),(4,3,'^ads?[0-9]+\.',1,NULL),(5,2,'(\.|^)darf\.example$',0,NULL),(6,1,'spiele.example',1,NULL);
INSERT INTO domainlist_by_group VALUES (1,0),(2,0),(3,0),(4,0),(5,0),(6,1),(6,3);
INSERT INTO client(id,ip,comment) VALUES (1,'192.168.1.20','Tablet'),(2,'AA:BB:CC:00:11:22','Fernseher'),(3,'192.168.2.0/24','Gastnetz'),(4,':eth1',NULL),(5,'laptop.lan',NULL),(6,'192.168.1.30','Zwei Gruppen');
INSERT INTO client_by_group VALUES (1,1),(2,0),(3,0),(4,0),(5,0),(6,0),(6,1),(6,3);