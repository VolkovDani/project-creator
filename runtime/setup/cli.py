"""Explicit installer. Standard library only; never downloads from up/doctor."""
import argparse
import contextlib
import fcntl
import hashlib
import http.client
import ipaddress
import json
import math
import os
from pathlib import Path
import platform
import re
import secrets
import shlex
import shutil
import signal
import stat
import socket
import subprocess
import sys
import time
import urllib.parse
import urllib.request

import gpu

UV_MIN_VERSION = (0, 12, 13)
UV_MIN_VERSION_TEXT = '.'.join(map(str, UV_MIN_VERSION))

MESSAGES = {
    'en': {
        'title': 'Install and run Project Creator on native Linux x86_64.',
        'setup': 'Check prerequisites, prepare the selected model providers and start the application.',
        'up': 'Start an installation already prepared by setup; no model downloads.',
        'clear-analysis-history': 'Preview or permanently clear finished analysis runs for one project.',
        'history_project': 'Project ID from the application URL /projects/<id>.',
        'history_confirm': 'Permanently delete the finished runs and their saved results.',
        'history_counts': 'Project {project}: finished runs eligible for deletion: {eligible}. Skipped: {skipped}.',
        'history_preview': 'Preview only. Repeat with --yes to permanently delete the finished runs and their results.',
        'history_deleted': 'Confirmed deletions: {deleted} of {eligible}.',
        'clear-process-graph-cache': 'Preview or clear saved process graph results for this installation.',
        'graph_cache_project': 'Limit the operation to the project ID from /projects/<id>.',
        'graph_cache_confirm': 'Delete the saved process graph results in the selected scope.',
        'graph_cache_installation': 'Whole installation',
        'graph_cache_scope': 'Project {project}',
        'graph_cache_preview': '{scope}. Saved process graph results: {count}. Repeat with --yes to clear them.',
        'graph_cache_deleted': '{scope}. Removed saved process graph results: {count}.',
        'clear-ai-cache': 'Preview or clear cached AI results from a selected section or group.',
        'ai_cache_section': 'Select one AI cache section.',
        'ai_cache_group': 'Select a group of AI cache sections.',
        'ai_cache_all': 'Select all AI cache sections.',
        'ai_cache_single_selector': 'Select exactly one section, group or --all.',
        'ai_cache_confirm': 'Delete the cached AI results in the selected scope.',
        'ai_cache_classification-meaning': 'classification meaning',
        'ai_cache_classification-form': 'classification form',
        'ai_cache_glossary-definitions': 'glossary definitions',
        'ai_cache_process-graphs': 'process graphs',
        'ai_cache_sync-process-graphs': 'synchronous process graphs',
        'ai_cache_search-embeddings': 'search embeddings',
        'ai_cache_project-chat-actions': 'project chat actions',
        'ai_cache_project-chat': 'project chat',
        'ai_cache_search': 'search',
        'ai_cache_classification': 'classification',
        'ai_cache_diagrams': 'diagrams',
        'ai_cache_glossary': 'glossary',
        'ai_cache_all_label': 'all AI cache sections',
        'ai_cache_preview': '{scope}. Cached entries for {selection}: {count}. Repeat with --yes to clear them.',
        'ai_cache_deleted': '{scope}. Removed cached entries for {selection}: {count}.',
        'down': 'Stop containers and the managed NPU runtime; preserve all data and weights.',
        'doctor': 'Check prerequisites and an existing installation; no downloads or changes.',
        'device': 'Select none (fresh-install default), a generator device or remote API mode (NPU uses CPU embeddings by default; --ollama-device can select Arc).',
        'ollama_device': 'Ollama device for embeddings; use with --device npu.',
        'models_configurator_dir': 'Manage the Models Configurator Compose stack in this local checkout.',
        'project': 'Keep the existing Compose project name; only sets the name on first setup.',
        'switch': 'Explicitly change execution device; keep existing data and pinned weights.',
        'locale': 'Diagnostic language.',
        'step': '[{step}] {detail}',
        'error': '{code}: {detail}\nRun ./project-creator doctor for diagnostics. Details: docs/setup-cli.md',
        'ready': 'Application: {url}\nUI/API and configured model roles verified. Diagnostics: ./project-creator doctor',
        'stopped': 'Stopped. Database volumes, model weights and configuration are preserved.',
        'remote_checks': 'Docker checks passed.',
        'checks': 'Prerequisites passed for {device}; RAM {ram:.1f} GiB, swap {swap:.1f} GiB, free disk {disk:.1f} GiB.',
        'doctor_ok': 'Installation diagnostics passed. Check configured roles again with ./project-creator up.',
        'prerequisites': 'Native Linux x86_64, Docker Engine + Compose v2, device access and sufficient memory/disk are required.',
        'config': 'Private configuration and stable Compose project.',
        'models': 'Local model download/cache, immutable digests and licenses.',
        'npu': 'Pinned Python environments, source snapshot, INT4 export and manifest.',
        'runtime': 'Managed NPU runtime, socket and profile.',
        'start': 'Build/start containers without deleting volumes.',
        'models_configurator': 'Start and verify the linked Models Configurator stack.',
        'verify': 'Check configured model roles using synthetic records.',
        'fixture': 'Synthetic diagnostic project retained: {id}',
        'download': 'Model download is explicit; interrupted files are reused on retry.',
        'gpu_id': 'GPU UUID/index (numeric Ollama Vulkan index for Arc/AMD Vulkan); explicit change requires --switch-device.',
        'gpu_detected': 'Detected {device}: {name}; backend {backend}; requested adapter {id}. Inference is checked separately.',
        'execution': '{role}: {device}, requested adapter {id}; GPU offload bytes {vram}, model bytes {size}. Partial offload is possible; adapter identity/full GPU execution is not established by this metric.',
        'execution_unchecked': '{role}: no loaded-model measurement; doctor does not run inference. Run up for a fresh offload check.',
    },
    'ru': {
        'title': 'Установка и запуск Project Creator на нативном Linux x86_64.',
        'setup': 'Проверить окружение, подготовить выбранные провайдеры моделей и запустить приложение.',
        'up': 'Запустить подготовленную установку без скачивания моделей.',
        'clear-analysis-history': 'Показать или безвозвратно удалить завершённые запуски анализа одного проекта.',
        'history_project': 'ID проекта из адреса приложения /projects/<id>.',
        'history_confirm': 'Безвозвратно удалить завершённые запуски и их сохранённые результаты.',
        'history_counts': 'Проект {project}. Завершённых запусков для удаления: {eligible}. Пропущено: {skipped}.',
        'history_preview': 'Предпросмотр. Для безвозвратного удаления запусков и их результатов повторите команду с --yes.',
        'history_deleted': 'Подтверждено удалений: {deleted} из {eligible}.',
        'clear-process-graph-cache': 'Показать или удалить сохранённые результаты построения графа процессов в этой установке.',
        'graph_cache_project': 'Ограничить операцию проектом по ID из адреса /projects/<id>.',
        'graph_cache_confirm': 'Удалить сохранённые результаты построения графа процессов в выбранной области.',
        'graph_cache_installation': 'Вся установка',
        'graph_cache_scope': 'Проект {project}',
        'graph_cache_preview': '{scope}. Сохранено результатов построения графа процессов: {count}. Для удаления повторите команду с --yes.',
        'graph_cache_deleted': '{scope}. Удалено сохранённых результатов построения графа процессов: {count}.',
        'clear-ai-cache': 'Показать или удалить сохранённые результаты ИИ в выбранном разделе или группе.',
        'ai_cache_section': 'Выбрать один раздел кеша ИИ.',
        'ai_cache_group': 'Выбрать группу разделов кеша ИИ.',
        'ai_cache_all': 'Выбрать все разделы кеша ИИ.',
        'ai_cache_single_selector': 'Выберите ровно один раздел, одну группу или --all.',
        'ai_cache_confirm': 'Удалить сохранённые результаты ИИ в выбранной области.',
        'ai_cache_classification-meaning': 'оценка смысла при классификации',
        'ai_cache_classification-form': 'оценка формы при классификации',
        'ai_cache_glossary-definitions': 'определения глоссария',
        'ai_cache_process-graphs': 'графы процессов',
        'ai_cache_sync-process-graphs': 'синхронные графы процессов',
        'ai_cache_search-embeddings': 'эмбеддинги поисковых запросов',
        'ai_cache_project-chat-actions': 'действия чата проекта',
        'ai_cache_project-chat': 'чат проекта',
        'ai_cache_search': 'поиск',
        'ai_cache_classification': 'классификация',
        'ai_cache_diagrams': 'диаграммы',
        'ai_cache_glossary': 'глоссарий',
        'ai_cache_all_label': 'все разделы кеша ИИ',
        'ai_cache_preview': '{scope}. Записей в кеше ({selection}): {count}. Для удаления повторите команду с --yes.',
        'ai_cache_deleted': '{scope}. Удалено записей из кеша ({selection}): {count}.',
        'down': 'Остановить контейнеры и управляемый NPU runtime, сохранить данные и веса.',
        'doctor': 'Проверить окружение и текущую установку без скачивания и изменений.',
        'device': 'Выберите none (новая установка), устройство генератора или режим удалённых API (для NPU embeddings по умолчанию работают на CPU; --ollama-device может выбрать Arc).',
        'ollama_device': 'Устройство Ollama для embeddings; используется вместе с --device npu.',
        'models_configurator_dir': 'Управлять Compose-стеком Models Configurator в указанном локальном репозитории.',
        'project': 'Сохранить имя существующего Compose-проекта; задаётся только при первой установке.',
        'switch': 'Явно изменить устройство, сохранить данные и закреплённые веса.',
        'locale': 'Язык диагностики.',
        'step': '[{step}] {detail}',
        'error': '{code}: {detail}\nДиагностика: ./project-creator doctor. Подробнее: docs/setup-cli.md',
        'ready': 'Приложение: {url}\nИнтерфейс, API и настроенные роли моделей проверены. Диагностика: ./project-creator doctor',
        'stopped': 'Остановлено. Тома БД, веса моделей и конфигурация сохранены.',
        'remote_checks': 'Проверка Docker пройдена.',
        'checks': 'Окружение для {device} проверено: RAM {ram:.1f} GiB, swap {swap:.1f} GiB, свободно {disk:.1f} GiB.',
        'doctor_ok': 'Диагностика установки пройдена. Повторная проверка настроенных ролей выполняется командой ./project-creator up.',
        'prerequisites': 'Нужны нативный Linux x86_64, Docker Engine + Compose v2, доступ к устройству, память и место на диске.',
        'config': 'Приватная конфигурация и постоянное имя Compose-проекта.',
        'models': 'Скачивание/кеш локальных моделей, закрепление digest и лицензий.',
        'npu': 'Закреплённые Python-окружения, snapshot исходников, экспорт INT4 и манифест.',
        'runtime': 'Управляемый NPU runtime, сокет и профиль.',
        'start': 'Сборка/запуск контейнеров с сохранением томов.',
        'models_configurator': 'Запуск и проверка подключённого стека Models Configurator.',
        'verify': 'Проверка настроенных ролей моделей на синтетических записях.',
        'fixture': 'Сохранён синтетический проект диагностики: {id}',
        'download': 'Скачивание явно запрошено; после прерывания готовые файлы используются повторно.',
        'gpu_id': 'UUID/индекс GPU (для Arc/AMD Vulkan числовой индекс Ollama Vulkan); смена требует --switch-device.',
        'gpu_detected': 'Обнаружено {device}: {name}; backend {backend}; выбран адаптер {id}. Inference проверяется отдельно.',
        'execution': '{role}: {device}, выбран адаптер {id}; GPU offload {vram} байт, модель {size} байт. Возможен частичный offload; метрика не подтверждает личность адаптера и полное выполнение на GPU.',
        'execution_unchecked': '{role}: нет измерения загруженной модели; doctor не запускает inference. Для новой проверки offload выполните up.',
    },
}


# User-facing explanations are translated; source tool diagnostics remain verbatim.
ERROR_MESSAGES = {
    'GPU_SELECTION': ('Неоднозначный или отсутствующий адаптер. Укажите --gpu-id из nvidia-smi/rocminfo либо индекс Vulkan из логов Ollama; подробности в docs/setup-cli.md.', 'Ambiguous or missing adapter. Set --gpu-id from nvidia-smi/rocminfo or the Vulkan index from Ollama logs; see docs/setup-cli.md.'),
    'GPU_UNSUPPORTED': ('AMD GPU не входит в матрицу закреплённого ROCm. Проверьте docs/setup-cli.md; подмена GFX target и fallback отключены.', 'AMD GPU is outside the pinned ROCm matrix. See docs/setup-cli.md; target spoofing and fallback are disabled.'),
    'API': ('API недоступен или отклонил запрос. Проверьте frontend/backend и их логи.', 'The API is unavailable or rejected a request. Check frontend/backend and their logs.'),
    'BUSY': ('Другая команда установки уже работает. Дождитесь её завершения.', 'Another installation command is active. Wait for it to finish.'),
    'CONFIG_FORMAT': ('Неподдерживаемый формат .env. Исправьте кавычки, дубли ключей или интерполяцию; файл сохраняется.', 'Unsupported .env format. Fix quoting, duplicate keys or interpolation; the file is preserved.'),
    'CONFIG_PROVIDER': ('Проверьте runtime, базовый URL и имя модели для каждой роли в приватном .env.', 'Check the runtime, base URL and model for each role in the private .env.'),
    'CONFIG_PORT': ('Некорректный APP_PORT. Задайте в .env число от 1024 до 65535.', 'Invalid APP_PORT. Set a number between 1024 and 65535 in .env.'),
    'CONFIG_PROJECT': ('Некорректное имя Compose-проекта. Используйте строчные латинские буквы, цифры, дефис или подчёркивание.', 'Invalid Compose project name. Use lowercase letters, digits, hyphens or underscores.'),
    'CONFIG_SECRET': ('Проверьте секреты в приватном .env: замените placeholders, используйте token от 32 символов и URL-safe пароль БД. Существующие значения сохранены.', 'Check secrets in private .env: replace placeholders, use a token of at least 32 characters and a URL-safe database password. Existing values are preserved.'),
    'CONFIG_STATE': ('Состояние установки отсутствует или повреждено. Выполните setup либо восстановите state.json.', 'Installation state is missing or invalid. Run setup or restore state.json.'),
    'DEVICE_ACCESS': ('Нет доступа к выбранному устройству. Проверьте драйвер, группу устройства и новый вход в систему по инструкции.', 'The selected device is inaccessible. Check the driver, device group and a new login using the device guide.'),
    'DEVICE_CHANGE': ('Для смены устройства повторите setup с --device и явным --switch-device.', 'To change devices, repeat setup with --device and explicit --switch-device.'),
    'DEVICE_DRIVER': ('Runtime не видит рабочее устройство. Проверьте kernel/userspace драйвер и firmware по инструкции устройства.', 'The runtime cannot find a working device. Check kernel/userspace drivers and firmware using the device guide.'),
    'DEVICE_EXECUTION': ('Выполнение на выбранном устройстве или профиль модели не подтверждены. Проверьте логи runtime; переход на другое устройство не принят.', 'Execution on the selected device or the model profile was not confirmed. Check runtime logs; device fallback was not accepted.'),
    'DOCKER': ('Docker Engine/Compose недоступен или не подходит. Установите Compose v2.20+, запустите Engine и проверьте права пользователя.', 'Docker Engine/Compose is unavailable or unsupported. Install Compose v2.20+, start Engine and check user permissions.'),
    'FIXTURE': ('Не удалось подготовить синтетический проект проверки. Проверьте API и повторите команду: checkpoint сохранён.', 'Could not prepare a synthetic verification project. Check the API and retry; checkpoints are preserved.'),
    'FIXTURE_CHANGED': ('Диагностический проект изменён вручную или содержит дубли. Сохраните изменения и проверьте проект/state.json перед повтором.', 'A diagnostic project was edited manually or contains duplicates. Preserve edits and inspect the project/state.json before retrying.'),
    'INDEX': ('Индексация синтетического требования не завершилась. Проверьте состояние индекса и логи embeddings/Ollama.', 'Synthetic requirement indexing did not finish. Check index state and embeddings/Ollama logs.'),
    'MODEL_API': ('Локальный Ollama API недоступен или вернул неверный ответ. Проверьте контейнер Ollama.', 'The local Ollama API is unavailable or returned an invalid response. Check the Ollama container.'),
    'MODEL_CONFIG': ('Некорректное имя локальной модели. Проверьте MODEL в .env; удалённые URL не поддерживаются.', 'Invalid local model name. Check MODEL in .env; remote URLs are unsupported.'),
    'MODEL_DIGEST': ('Не получен полный digest модели. Проверьте загрузку и локальную запись модели Ollama.', 'A complete model digest was not returned. Check the download and local Ollama model record.'),
    'MODEL_DRIFT': ('Модель отсутствует или отличается от закреплённого digest. Восстановите прежние веса; pin не изменяется автоматически.', 'The model is missing or differs from its pinned digest. Restore the original weights; the pin is not updated automatically.'),
    'MODEL_EMBEDDING': ('Проверка embeddings не вернула корректный вектор размерности 1024. Проверьте BGE-M3 и её профиль.', 'The embedding probe did not return a valid 1024-dimensional vector. Check BGE-M3 and its profile.'),
    'MODEL_EXPORT': ('Экспорт NPU не завершён или существующие веса требуют проверки. Проверьте exporter Python 3.12, disk TMPDIR и инструкцию восстановления.', 'NPU export is incomplete or existing weights require inspection. Check the Python 3.12 exporter, disk TMPDIR and recovery guide.'),
    'MODEL_LICENSE': ('Лицензия модели не получена. Проверьте происхождение и лицензию весов перед повтором.', 'The model license was not returned. Check weight provenance and license before retrying.'),
    'MODEL_MANIFEST': ('Не удалось создать или проверить манифест/профиль. Проверьте завершённый экспорт и целостность файлов.', 'Could not create or verify the manifest/profile. Check the completed export and file integrity.'),
    'MODELS_CONFIGURATOR': ('Проверьте путь к Models Configurator, приватную конфигурацию сборки, список моделей и логи Compose в его каталоге.', 'Check the Models Configurator checkout path, its private Compose settings, model inventory and Compose logs.'),
    'MODELS_NETWORK': ('Запустите Models Configurator отдельно и задайте PROJECT_CREATOR_MODELS_NETWORK либо подключите локальный репозиторий через setup --models-configurator-dir.', 'Start Models Configurator separately and set PROJECT_CREATOR_MODELS_NETWORK, or link the local checkout with setup --models-configurator-dir.'),
    'MODEL_QUALITY': ('Модель не прошла проверку ожидаемого вывода. Изучите синтетический проект; установка не помечена успешной.', 'The model failed an expected-finding check. Inspect the synthetic project; installation is not marked successful.'),
    'MODEL_RESPONSE': ('Анализ не завершён или ответ модели отклонён. Проверьте код ошибки анализа и логи runtime.', 'Analysis did not complete or the model response was rejected. Check the analysis error code and runtime logs.'),
    'MODEL_SOURCES': ('Ответ модели ссылается на неверные источники или версии. Изучите диагностический проект и ответ runtime.', 'The model response cites incorrect sources or versions. Inspect the diagnostic project and runtime response.'),
    'NPU_PID': ('Не удалось подтвердить личность управляемого NPU-процесса. Проверьте приватную запись PID; посторонние процессы не завершаются.', 'The managed NPU process identity could not be confirmed. Inspect the private PID record; unrelated processes are not terminated.'),
    'NPU_PROFILE': ('Профиль работающего NPU runtime отличается от настроенного. Выполните down, затем up.', 'The running NPU runtime profile differs from configuration. Run down, then up.'),
    'NPU_RUNTIME': ('NPU runtime не запустился или не прошёл проверку. Изучите logs/npu/runtime.log и состояние драйвера; fallback не включён.', 'The NPU runtime failed to start or pass health checks. Inspect logs/npu/runtime.log and the driver; fallback is disabled.'),
    'NPU_SOCKET': ('NPU-сокет недоступен или его владелец не подтверждён. Проверьте logs/npu/runtime.log, права и инструкцию восстановления сокета.', 'The NPU socket is unavailable or its owner is unverified. Check logs/npu/runtime.log, permissions and the socket recovery guide.'),
    'PLATFORM': ('Эта конфигурация не поддерживается. Нужен нативный Linux x86_64 с Docker Engine; подробная матрица приведена в инструкции.', 'This configuration is unsupported. Native Linux x86_64 with Docker Engine is required; see the support matrix.'),
    'PROJECT_CHANGE': ('Имя Compose-проекта отличается от сохранённого. Используйте прежнее имя, чтобы сохранить доступ к существующим томам.', 'The Compose project name differs from saved state. Use the original name to preserve access to existing volumes.'),
    'PYTHON': ('Для NPU нужны Python 3.12 и uv. Установите их отдельно, не заменяя системный Python.', 'NPU requires Python 3.12 and uv. Install them explicitly without replacing system Python.'),
    'UV_MISSING': ('Для окружений NPU нужен установленный uv. Установите uv отдельно по docs/setup-cli.md и повторите setup.', 'NPU environments require uv. Install uv separately as documented in docs/setup-cli.en.md, then repeat setup.'),
    'UV_VERSION': (f'Для окружений NPU нужен uv версии не ниже {UV_MIN_VERSION_TEXT}. Обновите uv по официальной инструкции и повторите setup.', f'NPU environments require uv {UV_MIN_VERSION_TEXT} or newer. Update uv using its official instructions, then repeat setup.'),
    'RESOURCES': ('Недостаточно RAM, swap или свободного диска. Освободите ресурсы по таблице в инструкции; измерения приведены в технической диагностике.', 'RAM, swap or free disk is insufficient. Free resources using the guide; measured values appear in technical diagnostics.'),
    'SOURCE_MANIFEST': ('Манифест исходных весов отсутствует или повреждён. Проверьте source.json и сохранённый revision перед повтором.', 'The source-weight manifest is missing or invalid. Inspect source.json and the saved revision before retrying.'),
    'UI': ('Интерфейс приложения недоступен. Проверьте Compose-сервисы, APP_PORT и логи frontend/backend.', 'The application UI is unavailable. Check Compose services, APP_PORT and frontend/backend logs.'),
    'COMMAND': ('Внешняя команда завершилась ошибкой. Проверьте текущий шаг и техническую диагностику инструмента.', 'An external command failed. Check the current step and tool diagnostics.'),
    'COMPOSE': ('Команда Docker Compose завершилась ошибкой. Проверьте конфигурацию, доступ к Engine и логи сервисов.', 'Docker Compose failed. Check configuration, Engine access and service logs.'),
    'PROCESS_GRAPH_CACHE': ('Операция с кешем графа процессов завершилась ошибкой. Проверьте, что backend-контейнер запущен и поддерживает эту команду.', 'The process graph cache operation failed. Check that the backend container is running and supports this command.'),
    'PROCESS_GRAPH_CACHE_SCOPE': ('Для --project-id укажите непустой ID проекта.', 'Provide a non-empty project ID for --project-id.'),
    'AI_CACHE': ('Операция с кешем ИИ завершилась ошибкой. Проверьте, что backend-контейнер запущен и поддерживает эту команду.', 'The AI cache operation failed. Check that the backend container is running and supports this command.'),
    'AI_CACHE_SCOPE': ('Для --project-id укажите непустой ID проекта.', 'Provide a non-empty project ID for --project-id.'),
    'MODEL_DOWNLOAD': ('Загрузка модели прервана или завершилась ошибкой. Проверьте сеть и повторите setup: готовые файлы кеша сохраняются.', 'The model download was interrupted or failed. Check the network and repeat setup; completed cache files are retained.'),
    'SOURCE_DOWNLOAD': ('Не удалось скачать или проверить исходные веса NPU. Проверьте сеть, source revision и контрольные суммы; повтор использует кеш.', 'Could not download or verify NPU source weights. Check the network, source revision and checksums; retry reuses the cache.'),
    'PYTHON_DOWNLOAD': ('Не удалось подготовить локальный Python 3.12. Проверьте uv, сеть и свободное место, затем повторите setup.', 'Could not prepare local Python 3.12. Check uv, network and free disk, then repeat setup.'),
    'PYTHON_ENV': ('Не удалось подготовить изолированное Python-окружение через uv. Проверьте Python и права на .npu.', 'Could not prepare an isolated Python environment with uv. Check Python and permissions on .npu.'),
    'PYTHON_INSTALL': ('Установка закреплённых NPU-зависимостей через uv завершилась ошибкой. Проверьте сеть, Python и logs/npu/*-install.json.', 'Pinned NPU dependency installation with uv failed. Check network, Python and logs/npu/*-install.json.'),
    'TOOLS_DOWNLOAD': ('Не удалось загрузить контейнер диагностического инструмента. Проверьте Docker registry и сеть, затем повторите setup.', 'Could not download the diagnostic tools container. Check Docker registry access and network, then repeat setup.'),
    'INTERRUPTED': ('Команда прервана. Повторите её: завершённые загрузки, экспорт и checkpoint сохранены.', 'The command was interrupted. Repeat it; completed downloads, exports and checkpoints are preserved.'),
    'LOCAL_STATE': ('Локальная операция завершилась ошибкой. Проверьте текущий шаг, права и приватное состояние установки.', 'A local operation failed. Check the current step, permissions and private installation state.'),
}
for _code, (_ru, _en) in ERROR_MESSAGES.items():
    MESSAGES['ru']['error.'+_code] = _ru
    MESSAGES['en']['error.'+_code] = _en
MESSAGES['ru']['technical'] = 'Техническая диагностика инструмента (исходный текст):'
MESSAGES['en']['technical'] = 'Technical tool diagnostic (original text):'


def describe_failure(error, lang):
    summary = MESSAGES[lang].get('error.'+error.code, MESSAGES[lang]['error.COMMAND'])
    return summary+'\n'+MESSAGES[lang]['technical']+' '+error.detail


class Failure(Exception):
    def __init__(self, code, detail):
        self.code, self.detail = code, detail
        super().__init__(f'{code}: {detail}')


def atomic(path, content, mode=0o600):
    path.parent.mkdir(parents=True, exist_ok=True, mode=0o700)
    temporary = path.with_name(path.name + '.tmp-' + secrets.token_hex(5))
    try:
        with open(temporary, 'x', opener=lambda p, flags: os.open(p, flags, mode)) as stream:
            stream.write(content)
            stream.flush()
            os.fsync(stream.fileno())
        os.replace(temporary, path)
    finally:
        temporary.unlink(missing_ok=True)


def read_env(path):
    return parse_env(path.read_text() if path.exists() else '')


def parse_env(content):
    values = {}
    for line in content.splitlines():
        line = line.strip()
        if not line or line.startswith('#'):
            continue
        match = re.fullmatch(r'(?:export\s+)?([A-Za-z_][A-Za-z_0-9]*)\s*=\s*(.*)', line)
        if not match:
            raise Failure('CONFIG_FORMAT', 'Unsupported .env syntax; use KEY=value or quoted literal values.')
        name, value = match.groups()
        try:
            words = shlex.split(value, comments=True)
        except ValueError:
            raise Failure('CONFIG_FORMAT', f'Invalid quoting for {name}.') from None
        if len(words) > 1 or '$' in value or '`' in value:
            raise Failure('CONFIG_FORMAT', f'Interpolation/multiline syntax is unsupported for {name}; use literal values.')
        if name in values:
            raise Failure('CONFIG_FORMAT', f'Duplicate setting {name}.')
        values[name] = words[0] if words else ''
    return values


class Config:
    def __init__(self, root):
        self.root = root.resolve()
        self.path = self.root / '.project-creator' / 'state.json'
        try:
            self.state = json.loads(self.path.read_text()) if self.path.exists() else {}
        except (ValueError, OSError):
            raise Failure('CONFIG_STATE', 'Cannot read state.json; restore it before retrying.') from None
        if not isinstance(self.state, dict) or self.state.get('version', 1) != 1:
            raise Failure('CONFIG_STATE', 'Unsupported setup state version.')
        self.values = read_env(self.root / '.env')

    def save(self):
        atomic(self.path, json.dumps(self.state, indent=2, ensure_ascii=False)+'\n')

    def update_env(self, updates):
        path = self.root / '.env'
        content = path.read_text() if path.exists() else ''
        for name, value in updates.items():
            if '\n' in value or '\r' in value or "'" in value or '$' in value:
                raise Failure('CONFIG_FORMAT', f'Unsupported literal value for {name}.')
            line = f"{name}='{value}'"
            pattern = rf'(?m)^[ \t]*(?:export[ \t]+)?{re.escape(name)}[ \t]*=.*$'
            if re.search(pattern, content):
                content = re.sub(pattern, lambda _: line, content)
            else:
                content += ('' if not content or content.endswith('\n') else '\n') + line + '\n'
        future = parse_env(content)
        atomic(path, content)
        self.values = future

    def runtime(self, role, device=None):
        device = device or self.state.get('device')
        if device == 'none':
            return None
        prefix = 'PROJECT_CREATOR_'+role+'_'
        if device == 'remote' and not any(value for key, value in self.values.items() if key.startswith(prefix)):
            return None
        default = 'openai-compatible' if device == 'remote' else 'ollama'
        if device == 'npu' and role == 'GENERATOR':
            default = 'openvino-npu'
        return self.values.get('PROJECT_CREATOR_'+role+'_RUNTIME') or default

    def validate_providers(self, device):
        if device == 'none':
            return
        classifier = self.classifier_runtime(device)
        if classifier not in (None, 'ollama', 'managed'):
            raise Failure('CONFIG_PROVIDER', 'Set PROJECT_CREATOR_RECORD_CLASSIFIER_RUNTIME to ollama or managed.')
        if classifier == 'managed':
            self.validate_managed_classifier()
        if device == 'remote' and self.uses_bundled_classifier():
            raise Failure('CONFIG_PROVIDER', 'Select a local device for the bundled Ollama record classifier.')
        if device == 'remote' and classifier != 'managed' and not any(self.runtime(role, device) for role in ('GENERATOR', 'EMBEDDING')):
            raise Failure('CONFIG_PROVIDER', 'Configure at least one API role in .env for remote mode.')
        for role in ('GENERATOR', 'EMBEDDING'):
            prefix = 'PROJECT_CREATOR_'+role
            runtime = self.runtime(role, device)
            if runtime is None:
                continue
            if device == 'remote':
                allowed = ('openai-compatible',)
            elif device == 'npu' and role == 'GENERATOR':
                allowed = ('openvino-npu',)
            else:
                allowed = ('ollama', 'openai-compatible')
            if runtime not in allowed:
                raise Failure('CONFIG_PROVIDER', f'{prefix}_RUNTIME conflicts with the selected device.')
            if runtime == 'openai-compatible':
                for suffix in ('_URL', '_MODEL'):
                    if not self.values.get(prefix+suffix, '').strip():
                        raise Failure('CONFIG_PROVIDER', f'Set {prefix+suffix} in .env for the remote provider.')
        if device not in ('remote', 'npu') and not self.uses_ollama(device):
            raise Failure('CONFIG_PROVIDER', 'Select --device remote when both providers are external.')

    def classifier_runtime(self, device=None):
        if device == 'none' or self.values.get('PROJECT_CREATOR_RECORD_CLASSIFIER') not in ('systemone-review', 'laya-review'):
            return None
        return self.values.get('PROJECT_CREATOR_RECORD_CLASSIFIER_RUNTIME') or 'ollama'

    def validate_managed_classifier(self):
        profile = self.values.get('PROJECT_CREATOR_RECORD_CLASSIFIER_PROFILE', '')
        if not re.fullmatch(r'(?:ollama|vllm)\.[a-zA-Z0-9][a-zA-Z0-9_.-]{0,79}\.[a-f0-9]{64}', profile):
            raise Failure('CONFIG_PROVIDER', 'Set PROJECT_CREATOR_RECORD_CLASSIFIER_PROFILE to the immutable decision profile ID.')
        endpoint = self.values.get('PROJECT_CREATOR_RECORD_CLASSIFIER_URL', '')
        try:
            url = urllib.parse.urlsplit(endpoint)
            host = url.hostname
            local = url.netloc in ('models-configurator', 'models-configurator:8317') or url.netloc.split(':', 1)[0] == 'localhost'
            if host and not local and '%' not in host:
                address = ipaddress.ip_address(host)
                mapped = getattr(address, 'ipv4_mapped', None)
                local = (mapped or address).is_loopback
            if (local and url.scheme == 'http' and url.port != 0 and url.username is None
                    and url.path in ('/v1', '/v1/') and not any(c.isspace() or c in '?#' for c in endpoint)):
                return
        except ValueError:
            pass
        raise Failure('CONFIG_PROVIDER', 'Set PROJECT_CREATOR_RECORD_CLASSIFIER_URL to http://models-configurator/v1, http://models-configurator:8317/v1 or a loopback HTTP API base ending in /v1.')

    def uses_bundled_classifier(self):
        if self.classifier_runtime() != 'ollama':
            return False
        endpoint = self.values.get('PROJECT_CREATOR_RECORD_CLASSIFIER_URL') or 'http://ollama:11434'
        try:
            return urllib.parse.urlsplit(endpoint).hostname == 'ollama'
        except ValueError:
            raise Failure('CONFIG_PROVIDER', 'Invalid record classifier URL.') from None

    def uses_ollama(self, device):
        if device == 'none':
            return False
        if self.uses_bundled_classifier():
            return True
        generator = self.runtime('GENERATOR', device)
        if generator == 'ollama' or self.runtime('EMBEDDING', device) == 'ollama':
            return True
        # NPU only serves analysis. Its optional pinned summary model still uses Ollama.
        return generator == 'openvino-npu' and bool(self.values.get('PROJECT_CREATOR_SUMMARY_MODEL'))

    def ensure(self, device, project=None, switch=False, gpu_id=None, ollama_device=None):
        if device not in gpu.DEVICES:
            raise Failure('CONFIG_STATE', 'Unknown device; use setup --help.')
        ollama_device = ollama_device or (self.state.get('ollama_device') if device == 'npu' else device) or ('cpu' if device == 'npu' else device)
        if ollama_device not in ('none', 'cpu', 'remote', *gpu.GPU_DEVICES) or (device != 'npu' and ollama_device != device):
            raise Failure('CONFIG_STATE', 'Ollama device must match the generator device except for NPU installations.')
        if gpu_id is not None:
            allowed = r'[0-9]+' if ollama_device in gpu.VULKAN_DEVICES else r'(?:[0-9]+|GPU-[a-fA-F0-9-]+)'
            if ollama_device not in gpu.GPU_DEVICES or not re.fullmatch(allowed, gpu_id):
                raise Failure('GPU_SELECTION', 'Use a numeric Ollama Vulkan index for Arc/AMD Vulkan, or one UUID/index for NVIDIA/AMD ROCm.')
        prior = self.state.get('device')
        if prior and prior != device and not switch:
            raise Failure('DEVICE_CHANGE', 'Use setup --device ... --switch-device to explicitly change devices.')
        desired = project or os.environ.get('COMPOSE_PROJECT_NAME') or self.values.get('COMPOSE_PROJECT_NAME') or self.root.name.lower()
        if not re.fullmatch(r'[a-z0-9][a-z0-9_-]*', desired):
            raise Failure('CONFIG_PROJECT', 'Use a lowercase Compose project name starting with a letter or digit.')
        if self.state.get('project') and self.state['project'] != desired:
            raise Failure('PROJECT_CHANGE', 'Project name differs from the saved installation; preserve the original volumes.')
        previous_ollama = self.state.get('ollama_device', 'cpu' if prior == 'npu' else prior)
        selected = gpu_id if gpu_id is not None else (self.state.get('gpu_id') if prior == device and previous_ollama == ollama_device else None)
        if prior == device and previous_ollama != ollama_device and not switch:
            raise Failure('DEVICE_CHANGE', 'Changing the Ollama device requires --switch-device.')
        if gpu_id is not None and prior == device and previous_ollama == ollama_device and self.state.get('gpu_id') != gpu_id and self.state.get('gpu_id') is not None and not switch:
            raise Failure('DEVICE_CHANGE', 'Changing the selected GPU requires --switch-device.')
        updates = {}
        if device != 'remote':
            updates['PROJECT_CREATOR_GPU_ID'] = (selected or '') if ollama_device in ('nvidia', 'amd') else ''
        if ollama_device in gpu.VULKAN_DEVICES and (gpu_id is not None or (previous_ollama != ollama_device and switch) or ollama_device == 'amd-vulkan'):
            updates['GGML_VK_VISIBLE_DEVICES'] = selected or ''
        for key in ('POSTGRES_PASSWORD', 'PROJECT_CREATOR_TOKEN'):
            value = self.values.get(key)
            if value is None:
                updates[key] = secrets.token_hex(24)
            elif not value or value.startswith('replace-') or (key == 'PROJECT_CREATOR_TOKEN' and len(value) < 32):
                raise Failure('CONFIG_SECRET', f'Replace the placeholder or invalid {key} privately in .env; existing values were preserved.')
        password = updates.get('POSTGRES_PASSWORD', self.values.get('POSTGRES_PASSWORD', ''))
        if not re.fullmatch(r'[A-Za-z0-9._~-]+', password):
            raise Failure('CONFIG_SECRET', 'POSTGRES_PASSWORD must be URL-safe for the existing Compose database URL.')
        port = self.values.get('APP_PORT', '3000')
        if not port.isdigit() or not 1024 <= int(port) <= 65535:
            raise Failure('CONFIG_PORT', 'APP_PORT must be between 1024 and 65535.')
        if 'APP_PORT' not in self.values:
            updates['APP_PORT'] = port
        if 'COMPOSE_PROJECT_NAME' not in self.values:
            updates['COMPOSE_PROJECT_NAME'] = desired
        self.update_env(updates)
        self.state.update(version=1, device=device, ollama_device=ollama_device, project=desired, gpu_id=selected)
        self.state.pop('execution', None)
        self.save()
        return dict(self.values)


class Runner:
    def run(self, args, *, capture=False, env=None, cwd=None, timeout=120, code='COMMAND', stdin=None):
        try:
            result = subprocess.run(list(map(str, args)), check=False, text=True, cwd=cwd,
                                    env=env, input=stdin, stdout=subprocess.PIPE if capture else None,
                                    stderr=subprocess.PIPE if capture else None, timeout=timeout)
        except FileNotFoundError:
            raise Failure(code, f'Required executable {Path(args[0]).name} is missing.') from None
        except subprocess.TimeoutExpired:
            raise Failure(code, f'{Path(args[0]).name} timed out; repeat setup to reuse completed artifacts.') from None
        if result.returncode:
            # Captured commands can contain secrets in their output; do not include it.
            raise Failure(code, f'{Path(args[0]).name} exited with status {result.returncode}; see the step and local tool diagnostics.')
        return result.stdout if capture else ''


CASES = [
    ('collision', [
        'При любом заказе оплата разрешена только банковской картой. Другие способы запрещены.',
        'При любом заказе оплата разрешена только наличными. Другие способы запрещены.']),
    ('compatible', ['Пользователь может оплатить заказ банковской картой.',
                    'Пользователь может выбрать оплату наличными вместо банковской карты.']),
    ('insufficient', ['Заказ должен быть обработан быстро.',
                      'Для некоторых заказов обработка может занимать больше времени.']),
]


ANALYSIS_FIELDS = 'id status outcome stale errorCode sources{id version text} findings{leftId rightId leftVersion rightVersion verdict explanation}'


def validate_analysis_sources(result, expected):
    actual = result.get('sources', [])
    if len(actual) != len(expected) or {x['id']: x for x in actual} != {x['id']: x for x in expected}:
        raise Failure('MODEL_SOURCES', 'Analysis source snapshots do not match the synthetic requirements.')


def validate_analysis(result, expected, verdict):
    if result.get('status') != 'completed':
        raise Failure('MODEL_RESPONSE', f'Analysis did not complete ({result.get("errorCode", "unknown")}).')
    expected_outcome = {'collision': 'possible_collision', 'compatible': 'no_collisions_found', 'insufficient': 'insufficient'}[verdict]
    if result.get('stale') or result.get('outcome') != expected_outcome:
        raise Failure('MODEL_QUALITY', f'Expected {verdict}; inspect synthetic diagnostic project before relying on analysis.')
    sources = {x['id']: x for x in expected}
    validate_analysis_sources(result, expected)
    findings = result.get('findings', [])
    for finding in findings:
        left, right = sources.get(finding.get('leftId')), sources.get(finding.get('rightId'))
        if not left or not right or left['id'] == right['id'] or finding.get('leftVersion') != left['version'] or finding.get('rightVersion') != right['version']:
            raise Failure('MODEL_SOURCES', 'Analysis cited an unknown source or incorrect version.')
    if len(findings) != 1 or findings[0].get('verdict') != verdict or not findings[0].get('explanation', '').strip():
        raise Failure('MODEL_QUALITY', f'Expected one explained {verdict} finding; inspect the diagnostic project.')


class UnixConnection(http.client.HTTPConnection):
    def __init__(self, path):
        super().__init__('localhost', timeout=5)
        self.path = str(path)

    def connect(self):
        self.sock = socket.socket(socket.AF_UNIX, socket.SOCK_STREAM)
        self.sock.settimeout(self.timeout)
        self.sock.connect(self.path)


def normalized_digest(value):
    """Ollama APIs accept full SHA256 with or without the algorithm prefix."""
    if isinstance(value, str) and re.fullmatch(r'(sha256:)?[a-f0-9]{64}', value):
        return 'sha256:' + value.removeprefix('sha256:')
    return None


class Installer:
    def __init__(self, root, runner=None, output=None, lang='ru'):
        self.root = root.resolve()
        self.config = Config(root)
        self.runner = runner or Runner()
        self.output = output or sys.stdout
        self.lang = lang
        self.models_network = None

    @property
    def npu(self):
        return self.root / '.npu'

    @property
    def logs(self):
        return self.root / 'logs' / 'npu'

    @property
    def url(self):
        return 'http://127.0.0.1:' + self.config.values.get('APP_PORT', '3000')

    def say(self, key, **params):
        print(MESSAGES[self.lang][key].format(**params), file=self.output, flush=True)

    def step(self, name):
        self.say('step', step=name, detail=MESSAGES[self.lang][name])

    def environment(self):
        # Compose shell variables override .env; never inherit an unrelated installation.
        return {key: value for key, value in os.environ.items()
                if not key.startswith(('PROJECT_CREATOR_', 'COMPOSE_', 'OLLAMA_', 'NPU_SOCKET_', 'GGML_', 'CUDA_', 'ROCR_', 'HIP_', 'HSA_', 'NVIDIA_'))
                and key not in ('POSTGRES_PASSWORD', 'APP_PORT', 'POSTGRES_PORT')}

    def models_directory(self, selection=None):
        if selection is None:
            selection = self.config.state.get('models_configurator_dir')
            if selection is None:
                return None
            if not isinstance(selection, str) or not Path(selection).is_absolute():
                raise Failure('MODELS_CONFIGURATOR', 'The saved checkout path must be absolute; repeat setup --models-configurator-dir.')
        directory = Path(selection).expanduser().resolve()
        if directory == self.root or not any((directory / name).is_file()
                                             for name in ('compose.yaml', 'compose.yml', 'docker-compose.yaml', 'docker-compose.yml')):
            raise Failure('MODELS_CONFIGURATOR', 'Select the Models Configurator checkout containing its Compose file.')
        return directory

    def models_compose(self, directory, *args, timeout=240):
        environment = {key: value for key, value in self.environment().items() if not key.startswith('MODELS_')}
        environment['PWD'] = str(directory)
        return self.runner.run(['docker', 'compose', *args], cwd=directory, env=environment,
                               capture=True, timeout=timeout, code='MODELS_CONFIGURATOR')

    def models_configuration(self, directory):
        try:
            rendered = json.loads(self.models_compose(directory, 'config', '--format', 'json'))
            manager = rendered['services']['models-configurator']
            inventory = next(Path(mount['source']) for mount in manager['volumes']
                             if mount['type'] == 'bind' and mount['target'] == '/etc/models.json')
            network = rendered['networks']['clients']['name']
            project = rendered['name']
            if not isinstance(network, str) or not network or not inventory.is_absolute() or not isinstance(project, str) or not project:
                raise ValueError
        except (KeyError, TypeError, ValueError, StopIteration):
            raise Failure('MODELS_CONFIGURATOR', 'Compose must define the manager service, its model inventory bind mount and its client network.') from None
        if project == self.config.state['project']:
            raise Failure('MODELS_CONFIGURATOR', 'Set a distinct COMPOSE_PROJECT_NAME in the manager checkout to keep the two Compose projects separate.')
        return inventory, network, project

    def wait_models_metadata(self, port, path, accept, detail, *, wait_seconds, timeout=2):
        deadline = time.monotonic() + wait_seconds
        while True:
            with contextlib.closing(http.client.HTTPConnection('127.0.0.1', port, timeout=timeout)) as connection:
                try:
                    connection.request('GET', path)
                    response = connection.getresponse()
                    if response.status == 200:
                        payload = json.loads(response.read(1_000_000))
                        if isinstance(payload, dict) and accept(payload):
                            return payload
                except (OSError, ValueError, http.client.HTTPException):
                    pass
            if time.monotonic() >= deadline:
                raise Failure('MODELS_CONFIGURATOR', detail)
            time.sleep(0.5)

    def models_ready(self, directory, roles, *, wait):
        published = self.models_compose(directory, 'port', 'models-configurator', '8317').strip()
        match = re.fullmatch(r'(?:127\.0\.0\.1|0\.0\.0\.0):([0-9]{1,5})', published)
        if not match or not 1 <= int(match[1]) <= 65535:
            raise Failure('MODELS_CONFIGURATOR', 'The manager must publish its API port 8317 on IPv4 loopback.')
        port = int(match[1])
        inventory = self.wait_models_metadata(
            port, '/v1/models', lambda payload: payload.get('object') == 'list' and isinstance(payload.get('data'), list),
            'The running manager did not return a valid /v1/models inventory on its published port.',
            wait_seconds=30 if wait else 0,
        )['data']
        readiness_profiles = {}
        for setting, (profile, capability) in roles.items():
            model = next((model for model in inventory if isinstance(model, dict) and
                          model.get('id') == profile and model.get('role') == capability), None)
            if model is None:
                raise Failure('MODELS_CONFIGURATOR', f'{setting} must be a {capability} profile listed by the linked manager at /v1/models.')
            provider = model.get('provider')
            if capability == 'decision':
                readiness_profiles[profile] = 'decision'
            elif provider in ('openvino-npu', 'openvino-bge'):
                readiness_profiles[profile] = provider
        if readiness_profiles:
            self.wait_models_metadata(
                port, '/status', lambda payload: self.models_profiles_ready(payload.get('models'), readiness_profiles),
                'The selected model profiles are not ready. Check the linked manager /status and the runtime logs.',
                wait_seconds=120 if wait else 0, timeout=7,
            )

    def models_profiles_ready(self, models, profiles):
        if not isinstance(models, list):
            return False
        ready = set()
        for model in models:
            if not isinstance(model, dict) or not isinstance(model.get('id'), str) or model.get('reachability') != 'reachable':
                continue
            profile = model['id']
            kind = profiles.get(profile)
            if kind == 'decision':
                field = 'listed' if profile.startswith('vllm.') else 'installed'
                if model.get('role') == 'decision' and model.get(field) is True:
                    ready.add(profile)
            # BGE needs its weights loaded. NPU may reload on demand after a cancelled request.
            elif model.get('listed') is True and (kind != 'openvino-bge' or model.get('loaded') is True):
                ready.add(profile)
        return profiles.keys() <= ready

    def model_clients(self, device):
        clients = [(role, 'MODEL', capability) for role, capability in (('GENERATOR', 'chat'), ('EMBEDDING', 'embeddings'))
                   if self.config.runtime(role, device) == 'openai-compatible']
        if self.config.classifier_runtime(device) == 'managed':
            clients.append(('RECORD_CLASSIFIER', 'PROFILE', 'decision'))
        return clients

    def models_roles(self, device):
        roles = {}
        for role, selection, capability in self.model_clients(device):
            try:
                host = urllib.parse.urlsplit(self.config.values.get(f'PROJECT_CREATOR_{role}_URL', '')).hostname
            except ValueError:
                continue
            if host == 'models-configurator':
                setting = f'PROJECT_CREATOR_{role}_{selection}'
                roles[setting] = (self.config.values.get(setting), capability)
        return roles

    def client_network(self, device):
        matches_manager = bool(self.models_roles(device))
        configured_network = self.config.values.get('PROJECT_CREATOR_MODELS_NETWORK')
        if matches_manager and self.models_network and configured_network and self.models_network != configured_network:
            raise Failure('MODELS_NETWORK', 'PROJECT_CREATOR_MODELS_NETWORK must match the linked manager checkout’s MODELS_NETWORK.')
        if self.model_clients(device):
            return configured_network or (self.models_network if matches_manager else None)
        return None

    def validate_models_project(self, project):
        if project != self.config.state.get('models_configurator_project'):
            raise Failure('MODELS_CONFIGURATOR', 'Restore the recorded manager Compose project name before retrying.')

    def check_models(self, device, *, start=False, initialize=False, directory=None):
        directory = directory or self.models_directory()
        self.models_network = None
        if directory:
            inventory, self.models_network, project = self.models_configuration(directory)
            previous_project = self.config.state.get('models_configurator_project')
            if initialize and previous_project and self.config.state['models_configurator_dir'] != str(directory):
                running = self.runner.run(['docker', 'ps', '--filter', f'label=com.docker.compose.project={previous_project}', '--quiet'],
                                          env=self.environment(), capture=True, code='MODELS_CONFIGURATOR')
                if running.strip():
                    raise Failure('MODELS_CONFIGURATOR', 'Run down before linking another Models Configurator checkout.')
            elif not initialize or previous_project:
                self.validate_models_project(project)
        network = self.client_network(device)
        roles = self.models_roles(device)
        if roles and not network:
            raise Failure('MODELS_NETWORK', 'Set PROJECT_CREATOR_MODELS_NETWORK or run setup --models-configurator-dir for a manager checkout.')
        if directory:
            if initialize and inventory == directory / 'models.json' and not inventory.exists():
                example = directory / 'models.example.json'
                if example.is_file():
                    contents = example.read_text()
                    try:
                        if json.loads(contents) != {'models': []}:
                            raise ValueError
                    except ValueError:
                        raise Failure('MODELS_CONFIGURATOR', 'Create models.json explicitly when models.example.json is invalid or has settings beyond an empty inventory.') from None
                    with contextlib.suppress(FileExistsError):
                        with inventory.open('x') as stream:
                            stream.write(contents)
                            stream.flush()
                            os.fchmod(stream.fileno(), 0o644)
            if not inventory.is_file():
                raise Failure('MODELS_CONFIGURATOR', 'Create the configured model inventory in the manager checkout before retrying.')
            if initialize:
                self.config.state.update(models_configurator_dir=str(directory), models_configurator_project=project)
                self.config.save()
            if start:
                self.step('models_configurator')
                self.models_compose(directory, 'up', '-d', '--build', '--wait', timeout=3600)
            self.models_ready(directory, roles, wait=start)
        if network:
            try:
                self.runner.run(['docker', 'network', 'inspect', '--', network], env=self.environment(),
                                capture=True, code='MODELS_NETWORK')
            except Failure:
                raise Failure('MODELS_NETWORK', 'The selected Docker network is unavailable. Start the manager or run setup --models-configurator-dir.') from None

    def compose(self, *args, capture=False, timeout=240, code='COMPOSE', stdin=None, allow_manual=False):
        project = self.config.state.get('project')
        if not project and (self.config.state or not allow_manual):
            raise Failure('CONFIG_STATE', 'Run setup first.')
        command = ['docker', 'compose', '--project-directory', str(self.root), '--env-file', str(self.root / '.env')]
        if project:
            command += ['--project-name', project]
        command += ['-f', str(self.root / 'compose.yml')]
        # A manual stack only needs the base file to exec its existing frontend.
        device = self.config.state.get('device') if project else 'none'
        if device not in gpu.DEVICES:
            raise Failure('CONFIG_STATE', 'Unknown saved device; restore installation state.')
        ollama_device = self.config.state.get('ollama_device', 'cpu') if device == 'npu' else device
        if device == 'npu' and ollama_device not in ('cpu', 'arc'):
            raise Failure('CONFIG_STATE', 'Unknown saved Ollama device; restore state or explicitly switch devices.')
        uses_ollama = self.config.uses_ollama(device)
        if uses_ollama and (device == 'cpu' or ollama_device in gpu.GPU_DEVICES):
            command += ['-f', str(self.root / gpu.OVERRIDES[ollama_device])]
        if device == 'npu':
            command += ['-f', str(self.root / gpu.OVERRIDES['npu'])]
        environment = self.environment()
        environment['COMPOSE_PROFILES'] = ''
        if device == 'remote' or (device == 'npu' and not uses_ollama):
            command += ['-f', str(self.root / 'compose.remote.yml')]
            if device == 'npu':
                environment['PROJECT_CREATOR_GENERATOR_RUNTIME'] = 'openvino-npu'
        if network := self.client_network(device):
            environment['PROJECT_CREATOR_MODELS_NETWORK'] = network
            command += ['-f', str(self.root / 'compose.models-configurator.yml')]
        if device == 'none':
            # Keep pins in .env available for a future explicit switch back to local inference.
            for key in self.config.values:
                if key.startswith(('PROJECT_CREATOR_GENERATOR_', 'PROJECT_CREATOR_EMBEDDING_',
                                   'PROJECT_CREATOR_SUMMARY_', 'PROJECT_CREATOR_RECORD_CLASSIFIER')):
                    environment[key] = ''
        # Saved selections are authoritative even if .env or the shell drifted.
        selected = self.gpu_id(ollama_device)
        if ollama_device in ('nvidia', 'amd'):
            if selected is not None and not re.fullmatch(r'(?:[0-9]+|GPU-[a-fA-F0-9-]+)', selected):
                raise Failure('GPU_SELECTION', 'Invalid saved GPU selector; restore state or explicitly switch devices.')
            environment['PROJECT_CREATOR_GPU_ID'] = selected or ('0' if ollama_device == 'nvidia' else '')
        elif ollama_device in gpu.VULKAN_DEVICES:
            if selected is not None and not re.fullmatch(r'[0-9]+', selected):
                raise Failure('GPU_SELECTION', 'Vulkan requires one numeric Ollama GPU index; explicitly switch devices if desired.')
            environment['GGML_VK_VISIBLE_DEVICES'] = selected or ''
        return self.runner.run(command + list(args), capture=capture, timeout=timeout, env=environment, code=code, stdin=stdin)

    def gpu_id(self, device):
        if self.config.state.get('ollama_device', self.config.state.get('device')) == device and self.config.state.get('gpu_id') is not None:
            return self.config.state['gpu_id']
        if device == 'arc':
            return self.config.values.get('GGML_VK_VISIBLE_DEVICES') or None
        return None

    def inspect_gpu(self, device, identifier=None):
        try:
            if device == 'nvidia':
                inventory = self.runner.run(['nvidia-smi', '--query-gpu=index,uuid,name,driver_version', '--format=csv,noheader'], capture=True, env=self.environment(), code='DEVICE_DRIVER')
                selected = gpu.select(gpu.nvidia_devices(inventory), identifier)
            elif device == 'amd':
                if not os.access('/dev/kfd', os.R_OK | os.W_OK):
                    raise Failure('DEVICE_ACCESS', 'AMD ROCm requires accessible /dev/kfd; install the supported driver and check groups.')
                inventory = self.runner.run(['rocminfo'], capture=True, env=self.environment(), code='DEVICE_DRIVER')
                selected = gpu.select(gpu.amd_devices(inventory), identifier)
            elif device in gpu.VULKAN_DEVICES:
                # Vulkan IDs are Ollama enumeration IDs, not DRM render-node numbers.
                vendor = '0x8086' if device == 'arc' else '0x1002'
                render_nodes = [p for p in Path('/sys/class/drm').glob('renderD*')
                                if (p/'device/vendor').is_file() and (p/'device/vendor').read_text().strip() == vendor]
                if not render_nodes:
                    raise Failure('DEVICE_ACCESS', f'No {device} render device detected.')
                if device == 'amd-vulkan' and not any(os.access('/dev/dri/'+p.name, os.R_OK | os.W_OK) for p in render_nodes):
                    raise Failure('DEVICE_ACCESS', 'AMD Vulkan requires an accessible AMD /dev/dri/renderD* device.')
                if identifier is not None and not re.fullmatch(r'[0-9]+', identifier):
                    raise Failure('GPU_SELECTION', 'Vulkan needs one numeric GPU ID from Ollama logs.')
                if len(render_nodes) > 1 and identifier is None:
                    raise Failure('GPU_SELECTION', 'Multiple vendor render devices; specify --gpu-id using Ollama Vulkan logs.')
                selected = dict(id=identifier, name=f'{device} render device (Vulkan identity requires runtime logs)', backend='Vulkan')
            else:
                raise Failure('CONFIG_STATE', f'Unknown GPU mode: {device}')
        except gpu.GPUError as error:
            raise Failure(error.code, str(error)) from None
        self.say('gpu_detected', device=device, name=selected['name'], backend=selected['backend'], id=selected['id'] or 'auto')
        return selected['id']

    def prerequisites(self, device, gpu_id=None):
        if platform.system() != 'Linux' or platform.machine() not in ('x86_64', 'amd64'):
            raise Failure('PLATFORM', MESSAGES[self.lang]['prerequisites'])
        version = self.runner.run(['docker', 'compose', 'version', '--short'], capture=True, code='DOCKER')
        match = re.match(r'v?(\d+)\.(\d+)(?:\.(\d+))?', version.strip())
        remote_overlay = device == 'remote' or (device == 'npu' and not self.config.uses_ollama(device))
        minimum = (2, 20, 2) if remote_overlay else (2, 20, 0)
        if not match or tuple(int(part or 0) for part in match.groups()) < minimum:
            required = '.'.join(map(str, minimum))
            raise Failure('DOCKER', f'Install Docker Compose v{required} or newer for this configuration.')
        try:
            info = json.loads(self.runner.run(['docker', 'info', '--format', '{{json .}}'], capture=True, code='DOCKER'))
        except ValueError:
            raise Failure('DOCKER', 'Invalid Docker Engine diagnostics.') from None
        if info.get('OSType') != 'linux' or 'desktop' in info.get('OperatingSystem', '').lower():
            raise Failure('PLATFORM', 'Use native Linux Docker Engine; Docker Desktop is outside the supported matrix.')
        if device in ('none', 'remote'):
            self.say('remote_checks')
            return
        if device == 'nvidia' and 'nvidia' not in info.get('Runtimes', {}):
            raise Failure('DEVICE_DRIVER', 'Configure NVIDIA Container Toolkit for Docker (nvidia-ctk runtime configure); CLI does not install drivers or restart Docker.')
        memory = {}
        for line in Path('/proc/meminfo').read_text().splitlines():
            key, value = line.split(':', 1)
            memory[key] = int(value.split()[0]) * 1024
        gib = 1024**3
        ram, swap = memory['MemTotal']/gib, memory['SwapTotal']/gib
        disk = shutil.disk_usage(self.root).free/gib
        # Already exported NPU weights need much less temporary space on restart.
        exported = (self.npu / 'profile.json').exists()
        ollama_prepared = all(self.config.values.get('PROJECT_CREATOR_'+role+'_DIGEST')
                              for role in ('EMBEDDING', 'GENERATOR') if self.config.runtime(role, device) == 'ollama')
        minimum_disk = (8 if exported else 50) if device == 'npu' else (6 if ollama_prepared else 24)
        if ram < (20 if device == 'npu' else 8) or ram+swap < (28 if device == 'npu' else 12) or disk < minimum_disk:
            raise Failure('RESOURCES', f'Need RAM >= {20 if device == "npu" else 8} GiB, RAM+swap >= {28 if device == "npu" else 12} GiB and disk >= {minimum_disk} GiB; found {ram:.1f}/{swap:.1f}/{disk:.1f}.')
        if device in ('npu', 'arc', 'amd', 'amd-vulkan'):
            devices = list(Path('/dev/accel').glob('accel*')) if device == 'npu' else list(Path('/dev/dri').glob('renderD*'))
            if not devices or not any(os.access(path, os.R_OK | os.W_OK) for path in devices):
                raise Failure('DEVICE_ACCESS', f'No accessible {device} device; install the vendor driver and check device groups. See docs/setup-cli.md.')
            if device == 'npu':
                if not Path('/sys/module/intel_vpu').exists():
                    raise Failure('DEVICE_DRIVER', 'intel_vpu is not loaded. Follow docs/intel-npu.md; CLI does not install drivers or change permissions.')
                if any('rootless' in option.lower() for option in info.get('SecurityOptions', [])):
                    raise Failure('DEVICE_ACCESS', 'NPU socket group mapping with rootless Docker needs manual configuration; use native rootful Engine for this automated path.')
        self.say('checks', device=device, ram=ram, swap=swap, disk=disk)
        if device in gpu.GPU_DEVICES:
            return self.inspect_gpu(device, gpu_id if gpu_id is not None else self.gpu_id(device))

    def ollama(self, path, body=None):
        # Node tools container reaches the private Compose service, not an exposed port.
        program = "const r=await fetch('http://ollama:11434'+process.argv[1],{method:process.argv[2]==='null'?'GET':'POST',headers:{'content-type':'application/json'},body:process.argv[2]==='null'?undefined:process.argv[2],signal:AbortSignal.timeout(30000)});if(!r.ok)process.exit(2);console.log(JSON.stringify(await r.json()));"
        text = self.compose('run', '--rm', '-T', '--no-deps', '--pull', 'never', '--entrypoint', 'node', 'model-info',
                            '--input-type=module', '-e', program, path, json.dumps(body), capture=True, code='MODEL_API')
        try:
            return json.loads(text)
        except ValueError:
            raise Failure('MODEL_API', 'Invalid local Ollama response.') from None

    def pin_model(self, model, role):
        if not re.fullmatch(r'[a-z0-9][a-z0-9._:/-]*', model) or any(x in model for x in ('..', '://')):
            raise Failure('MODEL_CONFIG', 'Use an explicit local Ollama model name.')
        records = self.config.state.setdefault('models', {})
        pin = records.get(model, {}).get('digest') or self.config.values.get('PROJECT_CREATOR_'+role+'_DIGEST')
        def digest():
            return next((item.get('digest') for item in self.ollama('/api/tags').get('models', []) if item.get('name') == model), None)
        actual = digest()
        if not actual:
            self.say('download')
            self.compose('exec', '-T', 'ollama', 'ollama', 'pull', model, timeout=7200, code='MODEL_DOWNLOAD')
            actual = digest()
        actual = normalized_digest(actual)
        if not actual:
            raise Failure('MODEL_DIGEST', 'Downloaded model has no complete immutable digest.')
        if pin and actual != normalized_digest(pin):
            raise Failure('MODEL_DRIFT', f'{model} differs from the saved digest; restore the pinned weights. No profile was changed.')
        details = self.ollama('/api/show', {'model': model})
        license_text = details.get('license', '')
        if not isinstance(license_text, str) or not license_text.strip():
            raise Failure('MODEL_LICENSE', f'No license returned for {model}; inspect model provenance before retrying.')
        records[model] = {'digest': actual, 'license': license_text, 'source': 'https://ollama.com/library/'+model,
                          'details': details.get('details', {})}
        self.config.save()
        self.config.update_env({'PROJECT_CREATOR_'+role+'_MODEL': model, 'PROJECT_CREATOR_'+role+'_DIGEST': actual})

    def uv_cli(self):
        executable = shutil.which('uv')
        if not executable:
            raise Failure('UV_MISSING', 'Install uv >= '+UV_MIN_VERSION_TEXT+' using the official uv instructions; the CLI does not install uv.')
        version = self.runner.run([executable, '--version'], capture=True, env=self.environment(), code='UV_VERSION').strip()
        match = re.match(r'^uv\s+(\d+)\.(\d+)\.(\d+)', version)
        if not match or tuple(map(int, match.groups())) < UV_MIN_VERSION:
            raise Failure('UV_VERSION', f'Requires uv >= {UV_MIN_VERSION_TEXT}; found {version or "an unrecognized version"}.')
        return executable, version

    def python_npu(self, uv=None):
        executable = shutil.which('python3.12')
        if executable:
            return executable
        python = self.npu / 'python/cpython-3.12.14-linux-x86_64-gnu/bin/python3.12'
        if not python.exists():
            uv = uv or self.uv_cli()[0]
            self.runner.run([uv, 'python', 'install', '3.12.14', '--install-dir', self.npu/'python', '--no-bin', '--cache-dir', self.npu/'uv-cache'], timeout=1200, code='PYTHON_DOWNLOAD')
        return str(python)

    def environments_npu(self, prepare_export=True):
        self.logs.mkdir(parents=True, exist_ok=True, mode=0o700)
        environments = [('runtime-env', 'requirements.txt')]
        if prepare_export:
            environments.insert(0, ('export-env', 'requirements-export.txt'))
        plans = []
        for name, requirement in environments:
            folder = self.npu/name
            requirements = self.root/'runtime/npu'/requirement
            digest = hashlib.sha256(requirements.read_bytes()).hexdigest()
            marker = folder/'project-creator-requirements.sha256'
            try:
                marker_data = json.loads(marker.read_text()) if marker.exists() else None
            except (OSError, ValueError):
                marker_data = None
            expected_marker = {'schema_version': 1, 'installer': 'uv', 'requirements_sha256': digest}
            plans.append((name, folder, requirements, digest, marker, (folder/'bin/python').exists(), marker_data == expected_marker))

        if any(not environment_exists or not marker_matches
               for _, _, _, _, _, environment_exists, marker_matches in plans):
            uv, uv_version = self.uv_cli()
            python = self.python_npu(uv=uv) if any(not plan[5] for plan in plans) else None
        else:
            uv = uv_version = python = None

        for name, folder, requirements, digest, marker, environment_exists, marker_matches in plans:
            environment_python = folder/'bin/python'
            if not environment_exists:
                self.runner.run([uv, 'venv', '--no-project', '--no-config', '--allow-existing', '--python', python,
                                 '--no-python-downloads', folder],
                                env=self.npu_environment(), code='PYTHON_ENV')
            expected_marker = {'schema_version': 1, 'installer': 'uv', 'requirements_sha256': digest}
            if not environment_exists or not marker_matches:
                report_path = self.logs/(name+'-install.json')
                freeze_path = self.npu/(name+'-freeze.txt')
                install_command = [uv, 'pip', 'install', '--python', environment_python,
                                   '--no-python-downloads', '--no-config', '--cache-dir', self.npu/'uv-cache',
                                   '--requirements', requirements]
                report = {
                    'schema_version': 1,
                    'report_format': 'project-creator.uv-install-diagnostics.v1',
                    'installer': 'uv',
                    'uv_version': uv_version,
                    'status': 'installing',
                    'python': str(environment_python),
                    'requirements_file': str(requirements.relative_to(self.root)),
                    'requirements_sha256': digest,
                    'install_command': list(map(str, install_command)),
                    'started_at': time.strftime('%Y-%m-%dT%H:%M:%SZ', time.gmtime()),
                }
                atomic(report_path, json.dumps(report, indent=2)+'\n')
                try:
                    self.runner.run(install_command, timeout=7200, env=self.npu_environment(), code='PYTHON_INSTALL')
                    self.runner.run([folder/'bin/opt_in_out', '--opt_out'], env=self.npu_environment(), code='PYTHON_ENV')
                    freeze = self.runner.run([uv, 'pip', 'freeze', '--python', environment_python,
                                              '--no-python-downloads', '--no-config'], capture=True, env=self.npu_environment(), code='PYTHON_ENV')
                    atomic(freeze_path, freeze)
                except Failure as error:
                    report.update(status='failed', failure_code=error.code,
                                  finished_at=time.strftime('%Y-%m-%dT%H:%M:%SZ', time.gmtime()))
                    atomic(report_path, json.dumps(report, indent=2)+'\n')
                    raise
                report.update(status='installed', freeze_file=str(freeze_path.relative_to(self.root)),
                              freeze_sha256=hashlib.sha256(freeze.encode()).hexdigest(),
                              installed_package_count=sum(bool(line.strip()) for line in freeze.splitlines()),
                              finished_at=time.strftime('%Y-%m-%dT%H:%M:%SZ', time.gmtime()))
                atomic(report_path, json.dumps(report, indent=2)+'\n')
                atomic(marker, json.dumps(expected_marker, sort_keys=True)+'\n')
        # Check userspace driver/runtime before downloading 15 GB of source weights.
        self.runner.run([self.npu/'runtime-env/bin/python', '-c', "import openvino as ov; c=ov.Core(); assert 'NPU' in c.available_devices, 'NPU unavailable'; print(c.get_property('NPU','FULL_DEVICE_NAME'))"], code='DEVICE_DRIVER', env=self.npu_environment())

    def npu_environment(self):
        result = self.environment()
        result.update(HF_HOME=str(self.npu/'huggingface'), HF_HUB_DISABLE_TELEMETRY='1', HF_HUB_DISABLE_IMPLICIT_TOKEN='1',
                      TMPDIR=str(self.npu/'export-tmp'), HF_HUB_DISABLE_PROGRESS_BARS='0',
                      UV_CACHE_DIR=str(self.npu/'uv-cache'), UV_NO_PROGRESS='1')
        (self.npu/'export-tmp').mkdir(parents=True, exist_ok=True)
        return result

    def download_npu(self):
        # SDK pins a commit once, resumes cache transfers and checks Safetensors SHA256 from LFS metadata.
        self.runner.run([self.npu/'export-env/bin/python', self.root/'runtime/setup/source.py', self.npu],
                        timeout=10800, env=self.npu_environment(), code='SOURCE_DOWNLOAD')
        try:
            source = json.loads((self.npu/'source.json').read_text())
        except (ValueError, OSError):
            raise Failure('SOURCE_MANIFEST', 'Missing or invalid verified source snapshot manifest.') from None
        self.config.state['source'] = source
        self.config.save()

    def manifest(self, model):
        value = self.runner.run([self.npu/'runtime-env/bin/python', self.root/'runtime/npu/npu_runtime.py', 'manifest',
            '--model', model, '--model-id', 'Qwen/Qwen2.5-7B-Instruct', '--revision', self.config.state['source']['revision'],
            '--license', 'Apache-2.0', '--export-command', 'TMPDIR=.npu/export-tmp optimum-cli export openvino --task text-generation-with-past --weight-format int4 --sym --ratio 1.0 --group-size -1',
            '--max-prompt-tokens', '2048', '--max-new-tokens', '512', '--output', self.npu/'profile.json'], capture=True, env=self.npu_environment(), code='MODEL_MANIFEST').strip()
        if not re.fullmatch(r'[a-f0-9]{64}', value):
            raise Failure('MODEL_MANIFEST', 'Manifest did not return a complete profile.')
        atomic(self.npu/'profile.sha256', value+'\n')
        return value

    def upgrade_npu_profile(self, model, profile):
        from runtime.npu import npu_runtime as runtime

        path = self.npu/'profile.json'
        try:
            manifest = runtime.strict_json(path.read_bytes())
            runtime.validate_manifest(manifest)
            saved = profile.read_text().strip()
            current = dict(manifest, runtime=runtime.VERSIONS)
            digest = runtime.profile_id(current)
            if manifest == current and saved == digest:
                return
            # An interrupted upgrade can leave the manifest ahead of its saved digest.
            index = runtime.SUPPORTED_VERSIONS.index(manifest['runtime'])
            for versions in runtime.SUPPORTED_VERSIONS[:index+1]:
                legacy = dict(manifest, runtime=versions)
                if runtime.profile_id(legacy) == saved:
                    break
            else:
                raise ValueError('manifest differs from the saved profile')
            runtime.verify_model(model, current)
        except (OSError, ValueError) as error:
            raise Failure('MODEL_MANIFEST', str(error)) from error
        self.stop_npu()
        atomic(self.npu/'profiles'/(saved+'.json'), runtime.canonical(legacy).decode()+'\n')
        atomic(path, runtime.canonical(current).decode()+'\n')
        atomic(profile, digest+'\n')

    def export_npu(self):
        model = self.npu/'models/qwen2.5-7b-int4'
        profile = self.npu/'profile.sha256'
        if model.exists() and profile.exists() and (self.npu/'profile.json').exists():
            self.upgrade_npu_profile(model, profile)
            return
        partial = self.npu/'models/qwen2.5-7b-int4.partial'
        if partial.exists():
            shutil.rmtree(partial)  # Only this CLI-owned incomplete export; source cache remains.
        if model.exists():
            marker = model/'project-creator-export.json'
            if marker.exists() and json.loads(marker.read_text()).get('revision') == self.config.state['source']['revision']:
                self.manifest(model)
                return
            raise Failure('MODEL_EXPORT', 'Existing export has no verified CLI completion marker/profile; preserve it and inspect recovery documentation.')
        source = Path(self.config.state['source']['path'])
        env = self.npu_environment()
        env.update(HF_HUB_OFFLINE='1', TRANSFORMERS_OFFLINE='1')
        self.runner.run([self.npu/'export-env/bin/optimum-cli', 'export', 'openvino', '--model', source,
                         '--task', 'text-generation-with-past', '--weight-format', 'int4', '--sym', '--ratio', '1.0', '--group-size', '-1', partial],
                        timeout=7200, env=env, code='MODEL_EXPORT')
        if not (partial/'openvino_model.xml').is_file() or not (partial/'openvino_model.bin').is_file():
            raise Failure('MODEL_EXPORT', 'Export did not produce complete IR files; retry setup.')
        shutil.copyfile(source/'LICENSE', partial/'SOURCE-LICENSE')
        freeze = self.npu/'export-env-freeze.txt'
        if freeze.exists():
            shutil.copyfile(freeze, partial/'export-freeze.txt')
        atomic(partial/'project-creator-export.json', json.dumps({'revision': self.config.state['source']['revision']}))
        partial.rename(model)
        self.manifest(model)

    def npu_health(self):
        connection = UnixConnection(self.npu/'run/runtime.sock')
        try:
            connection.request('GET', '/health')
            response = connection.getresponse()
            data = json.loads(response.read(65536))
            if response.status != 200:
                raise Failure('NPU_RUNTIME', 'Runtime health failed; inspect logs/npu/runtime.log.')
            return data
        except (OSError, ValueError, http.client.HTTPException):
            raise Failure('NPU_SOCKET', 'NPU socket is unavailable; inspect logs/npu/runtime.log and device permissions.') from None
        finally:
            connection.close()

    def process_stamp(self, pid):
        try:
            fields = Path(f'/proc/{pid}/stat').read_text().rsplit(')', 1)[1].split()
            return {'pid': pid, 'start': fields[19], 'boot': Path('/proc/sys/kernel/random/boot_id').read_text().strip()}
        except (OSError, IndexError):
            return None

    def process_identity(self, pid, record=None):
        try:
            raw = Path(f'/proc/{pid}/cmdline').read_bytes().split(b'\0')
            expected = record or {}
            stamp = self.process_stamp(pid)
            return bool(stamp and all(stamp[key] == expected.get(key) for key in ('pid', 'start', 'boot'))
                        and str(self.root/'runtime/npu/npu_runtime.py').encode() in raw and b'serve' in raw)
        except OSError:
            return False

    def socket_stamp(self):
        try:
            value = (self.npu/'run/runtime.sock').lstat()
            if not stat.S_ISSOCK(value.st_mode) or value.st_uid != os.getuid():
                return None
            return {'device': value.st_dev, 'inode': value.st_ino, 'uid': value.st_uid}
        except OSError:
            return None

    def runtime_record(self):
        path = self.npu/'runtime.pid'
        if not path.exists():
            return None
        try:
            record = json.loads(path.read_text())
            if not isinstance(record, dict) or not isinstance(record['pid'], int) or record['pid'] < 2 or not record.get('start') or not record.get('boot'):
                raise ValueError('invalid pid record')
            return record
        except (ValueError, KeyError):
            raise Failure('NPU_PID', 'Invalid managed process record; inspect it without killing unrelated processes.') from None

    def recover_socket(self, record):
        sock = self.npu/'run/runtime.sock'
        if not sock.exists():
            return
        stamp = self.socket_stamp()
        if not record or not stamp or record.get('socket') != stamp or self.process_identity(record['pid'], record):
            raise Failure('NPU_SOCKET', 'Socket ownership is unverified. Confirm the owner stopped it before removing a stale socket.')
        # A different live runtime may have reused the pathname; never unlink a working listener.
        try:
            self.npu_health()
        except Failure as error:
            if error.code != 'NPU_SOCKET':
                raise
        else:
            raise Failure('NPU_SOCKET', 'Socket has a live listener; stop its owner before starting another runtime.')
        if self.socket_stamp() != stamp:
            raise Failure('NPU_SOCKET', 'Socket changed during stale recovery; no path was removed.')
        sock.unlink()

    def start_npu(self):
        run = self.npu/'run'
        run.mkdir(parents=True, exist_ok=True, mode=0o750)
        os.chmod(run, 0o750)
        sock = run/'runtime.sock'
        if len(str(sock).encode()) > 100:
            raise Failure('NPU_SOCKET', 'Repository path is too long for the runtime socket; move the repository to a shorter path.')
        profile = (self.npu/'profile.sha256').read_text().strip()
        pidfile = self.npu/'runtime.pid'
        prior = self.runtime_record()
        if prior and self.process_identity(prior['pid'], prior):
            health = self.npu_health()
            if health != {'device': 'NPU', 'profile': profile}:
                raise Failure('NPU_PROFILE', 'Running runtime differs from the saved profile; run down before up.')
        else:
            self.recover_socket(prior)
            arguments = [str(self.npu/'runtime-env/bin/python'), str(self.root/'runtime/npu/npu_runtime.py'), 'serve',
                '--model', str(self.npu/'models/qwen2.5-7b-int4'), '--manifest', str(self.npu/'profile.json'),
                '--profile', profile, '--socket', str(sock), '--cache', str(self.npu/'compiled-cache')]
            self.logs.mkdir(parents=True, exist_ok=True, mode=0o700)
            with open(self.logs/'runtime.log', 'a', opener=lambda p, flags: os.open(p, flags, 0o600)) as log:
                process = subprocess.Popen(arguments, env=self.npu_environment(), stdin=subprocess.DEVNULL,
                                           stdout=log, stderr=log, start_new_session=True)
            record = self.process_stamp(process.pid)
            if not record:
                raise Failure('NPU_PID', 'Could not record managed runtime identity; inspect logs/npu/runtime.log.')
            atomic(pidfile, json.dumps(record)+'\n')
            deadline = time.monotonic()+600
            while True:
                if process.poll() is not None:
                    raise Failure('NPU_RUNTIME', 'NPU compilation/start failed; inspect logs/npu/runtime.log. No fallback was enabled.')
                try:
                    stamp = self.socket_stamp()
                    if stamp and record.get('socket') != stamp:
                        record['socket'] = stamp
                        atomic(pidfile, json.dumps(record)+'\n')
                    health = self.npu_health()
                    if health == {'device': 'NPU', 'profile': profile}:
                        break
                except Failure:
                    pass
                if time.monotonic() > deadline:
                    self.stop_npu()
                    raise Failure('NPU_RUNTIME', 'NPU compilation exceeded 10 minutes; inspect logs/npu/runtime.log.')
                time.sleep(0.5)
        self.config.update_env({'PROJECT_CREATOR_NPU_PROFILE': profile, 'NPU_SOCKET_DIR': str(run), 'NPU_SOCKET_GID': str(run.stat().st_gid)})

    def stop_npu(self):
        pidfile = self.npu/'runtime.pid'
        if not pidfile.exists():
            return
        record = self.runtime_record()
        pid = record['pid']
        if self.process_identity(pid, record):
            os.killpg(pid, signal.SIGTERM)
            deadline = time.monotonic()+10
            while self.process_identity(pid, record) and time.monotonic() < deadline:
                time.sleep(0.1)
            if self.process_identity(pid, record):
                os.killpg(pid, signal.SIGKILL)
                deadline = time.monotonic()+5
                while self.process_identity(pid, record) and time.monotonic() < deadline:
                    time.sleep(0.1)
            if self.process_identity(pid, record):
                raise Failure('NPU_PID', 'Managed process did not stop; inspect logs/npu/runtime.log before retrying.')
        self.recover_socket(record)
        pidfile.unlink(missing_ok=True)

    def probe_embedding(self):
        model = self.config.values.get('PROJECT_CREATOR_EMBEDDING_MODEL', 'bge-m3:567m')
        response = self.ollama('/api/embed', {'model': model, 'input': ['Synthetic installation verification.'], 'truncate': False})
        embeddings = response.get('embeddings', [])
        if len(embeddings) != 1 or len(embeddings[0]) != 1024 or not all(isinstance(v, (int, float)) and math.isfinite(v) for v in embeddings[0]) or not any(v != 0 for v in embeddings[0]):
            raise Failure('MODEL_EMBEDDING', 'Embedding probe did not return one finite nonzero 1024-dimensional vector.')
        self.check_execution('EMBEDDING')

    def check_execution(self, role):
        device = self.config.state['device']
        if self.config.runtime(role) in (None, 'openai-compatible'):
            return
        if device == 'npu' and role == 'GENERATOR':
            expected = self.config.values.get('PROJECT_CREATOR_NPU_PROFILE')
            if self.npu_health() != {'device': 'NPU', 'profile': expected}:
                raise Failure('DEVICE_EXECUTION', 'Generation did not confirm NPU execution with the configured profile.')
            return
        model = self.config.values['PROJECT_CREATOR_'+role+'_MODEL']
        digest = normalized_digest(self.config.values['PROJECT_CREATOR_'+role+'_DIGEST'])
        loaded = next((item for item in self.ollama('/api/ps').get('models', []) if item.get('name') == model), None)
        if (not digest or not loaded or normalized_digest(loaded.get('digest')) != digest
                or type(loaded.get('size_vram')) is not int or loaded['size_vram'] < 0):
            raise Failure('DEVICE_EXECUTION', f'Loaded {role.lower()} model/digest is not confirmed by Ollama.')
        uses_gpu = loaded['size_vram'] > 0
        execution_device = self.config.state.get('ollama_device', 'cpu') if device == 'npu' else device
        if uses_gpu != (execution_device in gpu.GPU_DEVICES):
            raise Failure('DEVICE_EXECUTION', f'{role} is not executing on the explicitly selected {execution_device} path. Inspect Ollama logs; no fallback accepted.')
        record = dict(device=execution_device, requested_gpu=self.gpu_id(execution_device), size_vram=loaded['size_vram'], size=loaded.get('size'))
        self.config.state.setdefault('execution', {})[role] = record
        if execution_device in gpu.GPU_DEVICES:
            self.say('execution', role=role, device=execution_device, id=record['requested_gpu'] or 'auto', vram=record['size_vram'], size=record['size'])

    def graphql(self, query, variables=None):
        client = Path(__file__).with_name('graphql.mjs').read_text()
        response = self.compose('exec', '-T', 'frontend', 'bun', '-e', client, capture=True, code='API', allow_manual=True,
                                stdin=json.dumps({'query': query, 'variables': variables or {}}))
        try:
            value = json.loads(response)
        except ValueError:
            raise Failure('API', 'The backend returned invalid JSON.') from None
        data = value.get('data') if isinstance(value, dict) else None
        if not isinstance(data, dict) or not data or value.get('errors'):
            raise Failure('API', 'GraphQL rejected the operation; inspect backend logs without publishing secrets.')
        return data

    def clear_analysis_history(self, project, confirmed):
        page_size = 100
        offset = 0
        runs = {}
        # Collect IDs before deleting. Deleting while paging shifts subsequent offsets.
        while True:
            page = self.graphql(
                'query($projectId:ID!,$limit:Int!,$offset:Int!){'
                'analysisHistory(projectId:$projectId,limit:$limit,offset:$offset){id status deletionScheduledFor}}',
                {'projectId': project, 'limit': page_size, 'offset': offset},
            )['analysisHistory']
            runs.update((run['id'], run) for run in page)
            if len(page) < page_size:
                break
            offset += len(page)

        eligible = [run for run in runs.values() if run['status'] in ('completed', 'failed')]
        self.say('history_counts', project=project, eligible=len(eligible), skipped=len(runs)-len(eligible))
        if not confirmed:
            if eligible:
                self.say('history_preview')
            return

        deleted = 0
        try:
            for run in eligible:
                variables = {'projectId': project, 'analysisId': run['id']}
                if run['deletionScheduledFor'] is None:
                    result = self.graphql(
                        'mutation($projectId:ID!,$analysisId:ID!){'
                        'scheduleAnalysisDeletion(projectId:$projectId,analysisId:$analysisId)}', variables)
                    if result['scheduleAnalysisDeletion'] is not True:
                        raise Failure('API', 'Scheduling analysis deletion was not confirmed.')
                result = self.graphql(
                    'mutation($projectId:ID!,$analysisId:ID!){'
                    'deleteMarkedAnalysis(projectId:$projectId,analysisId:$analysisId)}', variables)
                if result['deleteMarkedAnalysis'] is not True:
                    raise Failure('API', 'Permanent analysis deletion was not confirmed.')
                deleted += 1
        finally:
            self.say('history_deleted', deleted=deleted, eligible=len(eligible))

    def clear_process_graph_cache(self, project, confirmed):
        scope, count = self.run_cache_operation(['clear-process-graph-cache'], project, confirmed, 'PROCESS_GRAPH_CACHE')
        self.say('graph_cache_deleted' if confirmed else 'graph_cache_preview', scope=scope, count=count)

    def clear_ai_cache(self, selector, name, project, confirmed):
        command = ['clear-ai-cache', selector]
        if selector != '--all':
            command.append(name)
        scope, count = self.run_cache_operation(command, project, confirmed, 'AI_CACHE')
        label = MESSAGES[self.lang]['ai_cache_all_label' if selector == '--all' else 'ai_cache_' + name]
        self.say('ai_cache_deleted' if confirmed else 'ai_cache_preview', scope=scope, count=count, selection=label)

    def run_cache_operation(self, args, project, confirmed, code):
        command = ['exec', '-T', 'backend', '/app/server', *args]
        messages = MESSAGES[self.lang]
        scope = messages['graph_cache_installation']
        if project is not None:
            if not project.strip():
                raise Failure(code+'_SCOPE', 'Empty --project-id.')
            command += ['--project-id', project]
            scope = messages['graph_cache_scope'].format(project=project)
        if confirmed:
            command.append('--yes')
        count = self.compose(*command, capture=True, code=code).strip()
        if not re.fullmatch(r'[0-9]+', count):
            raise Failure(code, 'The backend did not return a cache entry count.')
        return scope, count

    def fixture(self, name, texts):
        records = self.config.state.setdefault('fixtures', {})
        record = records.setdefault(name, {})
        if not record.get('project'):
            # Persist an ownership marker before a potentially interrupted create response.
            record.setdefault('marker', secrets.token_hex(8))
            self.config.save()
            title = 'Installation diagnostic: '+name+' ['+record['marker']+']'
            offset = 0
            while True:
                page = self.graphql('query($offset:Int!){projects(limit:100,offset:$offset){id name}}', {'offset': offset})['projects']
                matches = [project['id'] for project in page if project['name'] == title]
                if matches:
                    if len(matches) != 1:
                        raise Failure('FIXTURE_CHANGED', 'Duplicate installation marker; inspect synthetic projects.')
                    record['project'] = matches[0]
                    break
                if len(page) < 100:
                    break
                offset += len(page)
            if not record.get('project'):
                result = self.graphql('mutation($input:ProjectInput!){createProject(input:$input){project{id} fieldErrors{code}}}', {'input': {'name': title, 'goal': 'Synthetic local AI installation verification.', 'description': 'Generated by project-creator setup. No customer data.'}})['createProject']
                if result.get('fieldErrors') or not result.get('project'):
                    raise Failure('FIXTURE', 'Could not create the synthetic diagnostic project.')
                record['project'] = result['project']['id']
            self.config.save()
            self.say('fixture', id=record['project'])
        project = record['project']
        # Discover requirements after an interrupted request before creating more.
        requirements = self.graphql('query($p:ID!){requirements(projectId:$p,limit:20,offset:0){id version text}}', {'p': project})['requirements']
        if len(requirements) > 2 or any(item['text'] not in texts for item in requirements):
            raise Failure('FIXTURE_CHANGED', 'The diagnostic project contains manual changes; preserve it and inspect state.json before a new diagnostic run.')
        for text in texts:
            if not any(item['text'] == text for item in requirements):
                result = self.graphql('mutation($input:CreateRequirementInput!){createRequirement(input:$input){requirement{id version text} fieldErrors{code}}}', {'input': {'projectId': project, 'text': text}})['createRequirement']
                if result.get('fieldErrors') or not result.get('requirement'):
                    raise Failure('FIXTURE', 'Could not create a synthetic requirement.')
                requirements.append(result['requirement'])
        if len(requirements) != 2 or len({item['text'] for item in requirements}) != 2:
            raise Failure('FIXTURE_CHANGED', 'Duplicate diagnostic requirements; inspect the diagnostic project.')
        if self.config.runtime('EMBEDDING') is None:
            return project, requirements
        for item in requirements:
            result = self.graphql('mutation($p:ID!,$r:ID!){indexRequirement(projectId:$p,requirementId:$r){status version errorCode}}', {'p': project, 'r': item['id']})['indexRequirement']
            if result['status'] != 'ready' or result['version'] != item['version']:
                raise Failure('INDEX', f'Synthetic requirement indexing failed ({result.get("errorCode", "unknown")}).')
        # An already-ready index can be reused without contacting the embedder.
        if self.config.runtime('EMBEDDING') == 'openai-compatible':
            hits = self.graphql('query($p:ID!,$text:String!){searchRequirements(projectId:$p,text:$text,limit:2){requirementId version}}',
                                {'p': project, 'text': texts[0]})['searchRequirements']
            expected = {(r['id'], r['version']) for r in requirements}
            if not hits or any((hit['requirementId'], hit['version']) not in expected for hit in hits):
                raise Failure('MODEL_SOURCES', 'Embedding search did not return current synthetic sources.')
        else:
            self.probe_embedding()
        return project, requirements

    def wait_analysis(self, project, result, expected):
        if result.get('status') != 'running':
            return result
        run_id = result.get('id')
        if not isinstance(run_id, str) or not run_id:
            raise Failure('MODEL_RESPONSE', 'Running analysis is missing its ID; cannot safely poll it.')
        # Twenty sequential pairs may each use the full 120-second model budget.
        deadline = time.monotonic() + 45*60
        while result.get('status') == 'running':
            validate_analysis_sources(result, expected)
            if result.get('stale'):
                raise Failure('MODEL_QUALITY', 'Analysis became stale while waiting; inspect the synthetic project.')
            remaining = deadline-time.monotonic()
            if remaining <= 0:
                raise Failure('MODEL_RESPONSE', 'Timed out waiting for the started analysis; progress remains saved in the project.')
            time.sleep(min(1, remaining))
            result = self.graphql('query($p:ID!){projectAnalysis(projectId:$p){'+ANALYSIS_FIELDS+'}}', {'p': project}).get('projectAnalysis')
            if not result or result.get('id') != run_id:
                raise Failure('MODEL_RESPONSE', 'Analysis run changed while waiting; refusing another attempt\'s result.')
        return result

    def verify(self):
        self.config.state['verified'] = False
        self.config.state['verification'] = {}
        self.config.save()
        if self.config.runtime('GENERATOR'):
            self.verify_generation()
        elif self.config.runtime('EMBEDDING'):
            self.fixture(*CASES[0])
        self.config.state['verified'] = True
        self.config.save()

    def verify_generation(self):
        for name, texts in CASES:
            project, expected = self.fixture(name, texts)
            result = self.graphql('mutation($p:ID!){startProjectAnalysis(projectId:$p,mode:"all"){'+ANALYSIS_FIELDS+'}}', {'p': project})['startProjectAnalysis']
            result = self.wait_analysis(project, result, expected)
            validate_analysis(result, expected, name)
            self.check_execution('GENERATOR')
            self.config.state.setdefault('verification', {})[name] = {'project': project, 'checkedAt': time.strftime('%Y-%m-%dT%H:%M:%SZ', time.gmtime()), 'device': self.config.state['device']}
            self.config.save()

    def up(self, *, start_models=True):
        device = self.config.state.get('device')
        if not device:
            raise Failure('CONFIG_STATE', 'Run setup first.')
        self.config.state['verified'] = False
        self.config.state.pop('execution', None)
        self.config.save()
        self.config.validate_providers(device)
        self.prerequisites(device)
        ollama_device = self.config.state.get('ollama_device', 'cpu') if device == 'npu' else device
        if device == 'npu' and ollama_device != 'cpu' and self.config.uses_ollama(device):
            self.prerequisites(ollama_device)
        if start_models:
            self.check_models(device, start=True)
        if device == 'npu':
            self.step('runtime')
            self.start_npu()
        self.step('start')
        self.compose('up', '-d', '--build', '--wait', '--wait-timeout', '600', timeout=3600)
        self.check_ui()
        self.step('verify')
        self.verify()
        self.say('ready', url=self.url)

    def check_ui(self):
        try:
            with urllib.request.urlopen(self.url, timeout=15) as response:
                if response.status != 200 or b'<html' not in response.read(1000000):
                    raise Failure('UI', 'Frontend did not return an HTML application page.')
        except OSError:
            raise Failure('UI', 'Frontend is unavailable; inspect docker compose logs.') from None
        self.graphql('{projects(limit:1,offset:0){id}}')

    def setup(self, device=None, project=None, switch=False, gpu_id=None, ollama_device=None, models_configurator_dir=None):
        device = device or self.config.state.get('device') or 'none'
        ollama_device = ollama_device or (self.config.state.get('ollama_device') if device == 'npu' else device) or ('cpu' if device == 'npu' else device)
        if device != 'npu' and ollama_device != device:
            raise Failure('CONFIG_STATE', '--ollama-device is only available with --device npu.')
        if gpu_id is not None and ollama_device not in gpu.GPU_DEVICES:
            raise Failure('GPU_SELECTION', '--gpu-id requires arc, nvidia, amd or amd-vulkan.')
        manager = self.models_directory(models_configurator_dir)
        self.config.validate_providers(device)
        selected = self.prerequisites(device, gpu_id=gpu_id)
        if device == 'npu' and ollama_device != 'cpu' and self.config.uses_ollama(device):
            selected = self.prerequisites(ollama_device, gpu_id=gpu_id)
        self.step('config')
        previous_device = self.config.state.get('device')
        self.config.ensure(device, project=project, switch=switch, gpu_id=selected, ollama_device=ollama_device)
        self.config.state['verified'] = False
        self.config.save()
        self.check_models(device, start=True, initialize=True, directory=manager)
        if previous_device == 'npu' and device != 'npu':
            self.stop_npu()
        # A newly selected NPU profile needs a nonempty profile variable even for parsing
        # the Compose tools service; use a placeholder only until preparation completes.
        if device == 'npu' and not self.config.values.get('PROJECT_CREATOR_NPU_PROFILE'):
            run = self.npu/'run'
            run.mkdir(parents=True, exist_ok=True, mode=0o750)
            self.config.update_env({'PROJECT_CREATOR_NPU_PROFILE': '0'*64, 'NPU_SOCKET_DIR': str(run), 'NPU_SOCKET_GID': str(run.stat().st_gid)})
        if self.config.uses_ollama(device):
            self.step('models')
            self.compose('up', '-d', '--build', '--wait', 'ollama', timeout=1800)
            pins = [(role, default) for role, default in [('EMBEDDING', 'bge-m3:567m'), ('GENERATOR', 'qwen2.5:7b')]
                    if self.config.runtime(role) == 'ollama']
            if pins:
                self.compose('pull', 'model-info', timeout=1800, code='TOOLS_DOWNLOAD')
                for role, default in pins:
                    self.pin_model(self.config.values.get('PROJECT_CREATOR_'+role+'_MODEL') or default, role)
        elif previous_device and previous_device != device:
            self.compose('stop', 'ollama')
        if device == 'npu':
            self.step('npu')
            exported = (self.npu/'profile.json').exists() and (self.npu/'profile.sha256').exists() and (self.npu/'models/qwen2.5-7b-int4').exists()
            self.environments_npu(prepare_export=not exported)
            if not exported:
                self.download_npu()
            self.export_npu()
        self.up(start_models=False)

    def down(self):
        self.compose('down', timeout=300)
        self.stop_npu()
        if directory := self.models_directory():
            _, _, project = self.models_configuration(directory)
            self.validate_models_project(project)
            self.models_compose(directory, 'stop', timeout=300)
        self.say('stopped')

    def doctor(self, device=None):
        if device and self.config.state.get('device') and device != self.config.state['device']:
            raise Failure('DEVICE_CHANGE', 'Doctor cannot reinterpret a saved installation as another device; switch with setup.')
        device = device or self.config.state.get('device') or 'none'
        self.prerequisites(device)
        ollama_device = self.config.state.get('ollama_device', 'cpu') if device == 'npu' else device
        if device == 'npu' and ollama_device != 'cpu' and self.config.uses_ollama(device):
            self.prerequisites(ollama_device)
        if self.config.state:
            self.config.validate_providers(device)
            self.check_models(device)
            self.compose('config', '--quiet', capture=True)
            self.check_ui()
            for role in ('EMBEDDING', 'GENERATOR'):
                if self.config.runtime(role) in (None, 'openai-compatible'):
                    continue
                if device == 'npu' and role == 'GENERATOR':
                    self.check_execution(role)
                    continue
                model = self.config.values.get('PROJECT_CREATOR_'+role+'_MODEL')
                pin = self.config.values.get('PROJECT_CREATOR_'+role+'_DIGEST')
                actual = next((item.get('digest') for item in self.ollama('/api/tags').get('models', []) if item.get('name') == model), None)
                if not normalized_digest(pin) or normalized_digest(pin) != normalized_digest(actual):
                    raise Failure('MODEL_DRIFT', f'{role} model is missing or differs from the pinned digest; repeat setup with the same device.')
                if ollama_device in gpu.GPU_DEVICES:
                    if any(item.get('name') == model for item in self.ollama('/api/ps').get('models', [])):
                        self.check_execution(role)
                    else:
                        self.say('execution_unchecked', role=role)
        self.say('doctor_ok')


@contextlib.contextmanager
def locked(root):
    directory = root/'.project-creator'
    directory.mkdir(exist_ok=True, mode=0o700)
    with open(directory/'setup.lock', 'a', opener=lambda p, flags: os.open(p, flags, 0o600)) as stream:
        try:
            fcntl.flock(stream, fcntl.LOCK_EX | fcntl.LOCK_NB)
        except BlockingIOError:
            raise Failure('BUSY', 'Another setup/up/down command is active; wait for it to complete.') from None
        yield


def main(root=None, argv=None):
    root = Path(root or Path(__file__).resolve().parents[2])
    argv = sys.argv[1:] if argv is None else argv
    lang = 'en' if '--lang=en' in argv or ('--lang' in argv and argv[argv.index('--lang')+1:][:1] == ['en']) else 'ru'
    messages = MESSAGES[lang]
    parser = argparse.ArgumentParser(description=messages['title'])
    parser.add_argument('--lang', choices=['ru', 'en'], default=lang, help=messages['locale'])
    sub = parser.add_subparsers(dest='command', required=True)
    for name in ('setup', 'up', 'down', 'doctor'):
        command = sub.add_parser(name, help=messages[name])
        if name in ('setup', 'doctor'):
            command.add_argument('--device', choices=gpu.DEVICES, help=messages['device'])
        if name == 'setup':
            command.add_argument('--project-name', help=messages['project'])
            command.add_argument('--switch-device', action='store_true', help=messages['switch'])
            command.add_argument('--gpu-id', help=messages['gpu_id'])
            command.add_argument('--ollama-device', choices=('cpu', 'arc'), help=messages['ollama_device'])
            command.add_argument('--models-configurator-dir', type=Path, help=messages['models_configurator_dir'])
    history = sub.add_parser('clear-analysis-history', help=messages['clear-analysis-history'],
                             description=messages['clear-analysis-history'], allow_abbrev=False)
    history.add_argument('--project-id', required=True, help=messages['history_project'])
    history.add_argument('--yes', action='store_true', help=messages['history_confirm'])
    graph_cache = sub.add_parser('clear-process-graph-cache', help=messages['clear-process-graph-cache'],
                                 description=messages['clear-process-graph-cache'], allow_abbrev=False)
    graph_cache.add_argument('--project-id', help=messages['graph_cache_project'])
    graph_cache.add_argument('--yes', action='store_true', help=messages['graph_cache_confirm'])
    ai_cache = sub.add_parser('clear-ai-cache', help=messages['clear-ai-cache'],
                              description=messages['clear-ai-cache'], allow_abbrev=False)
    selection = ai_cache.add_mutually_exclusive_group(required=True)
    selection.add_argument('--section', action='append',
                           choices=('classification-meaning', 'classification-form', 'glossary-definitions', 'process-graphs',
                                    'sync-process-graphs', 'search-embeddings', 'project-chat-actions'),
                           help=messages['ai_cache_section'])
    selection.add_argument('--group', action='append', choices=('classification', 'diagrams', 'glossary', 'search', 'project-chat'), help=messages['ai_cache_group'])
    selection.add_argument('--all', action='count', help=messages['ai_cache_all'])
    ai_cache.add_argument('--project-id', help=messages['graph_cache_project'])
    ai_cache.add_argument('--yes', action='store_true', help=messages['ai_cache_confirm'])
    args = parser.parse_args(argv)
    if args.command == 'clear-ai-cache':
        names = args.section or args.group or ['all'] * args.all
        if len(names) != 1:
            ai_cache.error(messages['ai_cache_single_selector'])
    try:
        app = Installer(root, lang=args.lang)
        if args.command == 'doctor':
            app.doctor(args.device)
        elif args.command == 'clear-analysis-history':
            app.clear_analysis_history(args.project_id, args.yes)
        elif args.command == 'clear-process-graph-cache':
            app.clear_process_graph_cache(args.project_id, args.yes)
        elif args.command == 'clear-ai-cache':
            selector = '--section' if args.section else '--group' if args.group else '--all'
            app.clear_ai_cache(selector, names[0], args.project_id, args.yes)
        else:
            with locked(root):
                if args.command == 'setup':
                    app.setup(args.device, project=args.project_name, switch=args.switch_device, gpu_id=args.gpu_id,
                              ollama_device=args.ollama_device, models_configurator_dir=args.models_configurator_dir)
                else:
                    getattr(app, args.command)()
        return 0
    except Failure as error:
        print(messages['error'].format(code=error.code, detail=describe_failure(error, args.lang)), file=sys.stderr)
        return 1
    except KeyboardInterrupt:
        print(messages['error'].format(code='INTERRUPTED', detail=describe_failure(Failure('INTERRUPTED', 'Repeat the same command; completed downloads and exports are retained.'), args.lang)), file=sys.stderr)
        return 130
    except (OSError, ValueError, KeyError) as error:
        # Avoid tracebacks containing configuration values or user model responses.
        print(messages['error'].format(code='LOCAL_STATE', detail=describe_failure(Failure('LOCAL_STATE', f'Local operation failed ({type(error).__name__}); inspect the current step and private state.'), args.lang)), file=sys.stderr)
        return 1


if __name__ == '__main__':
    sys.exit(main())

