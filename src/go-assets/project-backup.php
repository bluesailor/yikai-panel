<?php
declare(strict_types=1);

if (PHP_SAPI !== 'cli') {
    http_response_code(404);
    exit;
}
require __DIR__ . '/db-config-parser.php';
require __DIR__ . '/database-transfer.php';

function replaceBackupDefinitions(string $file, array $values, array $add = []): void
{
    $text = file_get_contents($file);
    if ($text === false) {
        throw new RuntimeException('Cannot read the staged project configuration.');
    }
    $definitions = definitions($text);
    $replacements = [];
    $prefix = '';
    foreach ($values as $key => $value) {
        if (isset($definitions[$key])) {
            $definition = $definitions[$key];
            $replacements[] = [$definition['start'], $definition['length'], var_export($value, true)];
        } elseif (in_array($key, $add, true)) {
            $prefix .= 'define(' . var_export($key, true) . ', ' . var_export($value, true) . ");\n";
        } else {
            throw new RuntimeException('Missing staged configuration field: ' . $key);
        }
    }
    if ($prefix !== '') {
        $replacements[] = [min(array_column($definitions, 'statementStart')), 0, $prefix];
    }
    usort($replacements, static fn(array $a, array $b): int => $b[0] <=> $a[0]);
    foreach ($replacements as [$offset, $length, $value]) {
        $text = substr_replace($text, $value, $offset, $length);
    }
    if (file_put_contents($file, $text) !== strlen($text)) {
        throw new RuntimeException('Cannot write the staged project configuration.');
    }
}

function sqliteBackup(string $source, string $destination): void
{
    $sourceDB = new SQLite3($source, SQLITE3_OPEN_READONLY);
    $sourceDB->enableExceptions(true);
    $sourceDB->busyTimeout(5000);
    $destinationDB = new SQLite3($destination, SQLITE3_OPEN_READWRITE | SQLITE3_OPEN_CREATE);
    $destinationDB->enableExceptions(true);
    try {
        if (!$sourceDB->backup($destinationDB) || $destinationDB->querySingle('PRAGMA integrity_check') !== 'ok') {
            throw new RuntimeException('Could not verify the SQLite snapshot.');
        }
    } finally {
        $destinationDB->close();
        $sourceDB->close();
    }
}

try {
    $request = json_decode(stream_get_contents(STDIN), true, 512, JSON_THROW_ON_ERROR);
    $files = __DIR__ . '/files';
    $sqlite = '/storage/database.sqlite';
    $manual = false;
    switch ($request['action']) {
        case 'snapshot-sqlite':
            $source = $request['source'];
            $config = inspect($source);
            if ($config['configFile'] !== '' &&
                ($config['driver'] !== 'sqlite' || realpath($config['sqlitePath']) !== realpath($source . $sqlite))) {
                throw new RuntimeException('The application SQLite database is outside the supported storage/database.sqlite location.');
            }
            sqliteBackup($source . $sqlite, __DIR__ . '/sqlite.db');
            break;
        case 'restore-sqlite':
            // Validate and normalize the archived database before it becomes part of the project.
            $archiveDB = $files . $sqlite;
            sqliteBackup($archiveDB, __DIR__ . '/sqlite.db');
            foreach (['', '-wal', '-shm', '-journal'] as $suffix) {
                if (is_file($archiveDB . $suffix) && !unlink($archiveDB . $suffix)) {
                    throw new RuntimeException('Cannot replace the archived SQLite database.');
                }
            }
            if (!rename(__DIR__ . '/sqlite.db', $archiveDB)) {
                throw new RuntimeException('Cannot place the restored SQLite database.');
            }
            if (is_file($files . '/config/config.php') && is_file($files . '/includes/init.php')) {
                $file = $files . '/config/config.php';
                $definitions = definitions((string)file_get_contents($file));
                if (($definitions['DB_DRIVER']['value'] ?? null) === 'sqlite' && isset($definitions['DB_PATH'])) {
                    replaceBackupDefinitions($file, ['DB_PATH' => str_replace('\\', '/', $request['directory']) . $sqlite]);
                } else {
                    $manual = true;
                }
            } else {
                $manual = true;
            }
            break;
        case 'restore-mysql':
            relocateDump(__DIR__ . '/database.sql', __DIR__ . '/relocated.sql', $request['sourceName'], $request['name'], $request['modern']);
            $config = inspect($files);
            if ($config['driver'] === 'mysql' && $config['name'] === $request['sourceName'] && $config['host'] === '127.0.0.1') {
                $wp = $config['kind'] === 'wordpress';
                $values = [
                    'DB_HOST' => $wp ? '127.0.0.1:' . $request['port'] : '127.0.0.1',
                    'DB_NAME' => $request['name'],
                    'DB_USER' => $request['name'],
                    ($wp ? 'DB_PASSWORD' : 'DB_PASS') => $request['password'],
                ];
                if (!$wp) {
                    $values['DB_PORT'] = (string)$request['port'];
                }
                replaceBackupDefinitions($files . '/' . $config['configFile'], $values, ['DB_PORT']);
            } else {
                $manual = true;
            }
            break;
        default:
            throw new RuntimeException('Unknown project backup action.');
    }
    echo json_encode(['Manual' => $manual], JSON_THROW_ON_ERROR);
} catch (Throwable $error) {
    fwrite(STDERR, $error->getMessage());
    exit(1);
}
