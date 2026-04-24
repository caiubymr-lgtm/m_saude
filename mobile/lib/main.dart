import 'dart:convert';
import 'dart:io';

import 'package:flutter/material.dart';
import 'package:http/http.dart' as http;
import 'package:http_parser/http_parser.dart';
import 'package:image_picker/image_picker.dart';
import 'package:mime/mime.dart';
import 'package:shared_preferences/shared_preferences.dart';

void main() {
  runApp(const MSaudeApp());
}

class MSaudeApp extends StatelessWidget {
  const MSaudeApp({super.key});

  @override
  Widget build(BuildContext context) {
    final colorScheme = ColorScheme.fromSeed(
      seedColor: const Color(0xFF006A6A),
      brightness: Brightness.light,
    );

    return MaterialApp(
      debugShowCheckedModeBanner: false,
      title: 'M Saude',
      theme: ThemeData(
        colorScheme: colorScheme,
        useMaterial3: true,
        cardTheme: CardThemeData(
          elevation: 0,
          color: colorScheme.surfaceContainerLow,
          shape: RoundedRectangleBorder(
            borderRadius: BorderRadius.circular(8),
            side: BorderSide(color: colorScheme.outlineVariant),
          ),
        ),
        inputDecorationTheme: InputDecorationTheme(
          border: OutlineInputBorder(borderRadius: BorderRadius.circular(8)),
          isDense: true,
        ),
      ),
      home: const ExamVaultPage(),
    );
  }
}

class ExamVaultPage extends StatefulWidget {
  const ExamVaultPage({super.key});

  @override
  State<ExamVaultPage> createState() => _ExamVaultPageState();
}

class _ExamVaultPageState extends State<ExamVaultPage> {
  static const _defaultBaseUrl = String.fromEnvironment(
    'API_BASE_URL',
    defaultValue: 'http://192.168.1.100:8080',
  );

  final _apiBaseController = TextEditingController(text: _defaultBaseUrl);
  final _tokenController = TextEditingController(text: 'patient-dev-token');
  final _examTypeController = TextEditingController();
  final _picker = ImagePicker();

  DateTime? _occurredAt;
  XFile? _selectedFile;
  List<ExamRecord> _records = [];
  bool _busy = false;
  bool _loadingSettings = true;
  String? _lastMessage;

  ApiClient get _client =>
      ApiClient(baseUrl: _apiBaseController.text, token: _tokenController.text);

  @override
  void initState() {
    super.initState();
    _loadSettings();
  }

  @override
  void dispose() {
    _apiBaseController.dispose();
    _tokenController.dispose();
    _examTypeController.dispose();
    super.dispose();
  }

  Future<void> _loadSettings() async {
    final prefs = await SharedPreferences.getInstance();
    setState(() {
      _apiBaseController.text =
          prefs.getString('apiBaseUrl') ?? _defaultBaseUrl;
      _tokenController.text =
          prefs.getString('patientToken') ?? 'patient-dev-token';
      _loadingSettings = false;
    });
  }

  Future<void> _saveSettings() async {
    final prefs = await SharedPreferences.getInstance();
    await prefs.setString('apiBaseUrl', _apiBaseController.text.trim());
    await prefs.setString('patientToken', _tokenController.text.trim());
  }

  Future<void> _testServer() async {
    await _runTask(() async {
      await _saveSettings();
      await _client.health();
      await _refreshRecords(showBusy: false);
      _showMessage('Server connection is working.');
    });
  }

  Future<void> _pickImage(ImageSource source) async {
    final file = await _picker.pickImage(
      source: source,
      imageQuality: 92,
      maxWidth: 2400,
    );
    if (file != null) {
      setState(() {
        _selectedFile = file;
        _lastMessage = null;
      });
    }
  }

  Future<void> _chooseDate() async {
    final now = DateTime.now();
    final picked = await showDatePicker(
      context: context,
      firstDate: DateTime(now.year - 20),
      lastDate: now,
      initialDate: _occurredAt ?? now,
    );
    if (picked != null) {
      setState(() => _occurredAt = picked);
    }
  }

  Future<void> _uploadExam() async {
    final file = _selectedFile;
    if (file == null) {
      _showMessage('Choose or capture an exam image first.');
      return;
    }

    await _runTask(() async {
      await _saveSettings();
      final record = await _client.uploadExam(
        file: file,
        examType: _examTypeController.text.trim(),
        occurredAt: _occurredAt,
      );
      setState(() {
        _selectedFile = null;
        _records = [record, ..._records.where((item) => item.id != record.id)];
      });
      _showMessage('Exam saved. OCR status: ${record.ocr.status}.');
    });
  }

  Future<void> _refreshRecords({bool showBusy = true}) async {
    Future<void> refresh() async {
      await _saveSettings();
      final records = await _client.listRecords();
      setState(() => _records = records);
    }

    if (showBusy) {
      await _runTask(refresh);
    } else {
      await refresh();
    }
  }

  Future<void> _openShareSheet(ExamRecord record) async {
    final options = await showModalBottomSheet<ShareOptions>(
      context: context,
      isScrollControlled: true,
      builder: (context) => ShareOptionsSheet(record: record),
    );
    if (options == null) {
      return;
    }

    await _runTask(() async {
      final result = await _client.createShare(record.id, options);
      if (!mounted) {
        return;
      }
      await showDialog<void>(
        context: context,
        builder: (context) => AlertDialog(
          title: const Text('Share link created'),
          content: SelectableText(result.url),
          actions: [
            TextButton(
              onPressed: () => Navigator.of(context).pop(),
              child: const Text('Close'),
            ),
          ],
        ),
      );
    });
  }

  Future<void> _openShareManager(ExamRecord record) async {
    await showModalBottomSheet<void>(
      context: context,
      isScrollControlled: true,
      builder: (context) => ShareManagerSheet(
        client: _client,
        record: record,
        onMessage: _showMessage,
      ),
    );
  }

  Future<void> _runTask(Future<void> Function() action) async {
    if (_busy) {
      return;
    }
    setState(() {
      _busy = true;
      _lastMessage = null;
    });
    try {
      await action();
    } on ApiException catch (error) {
      _showMessage(error.message);
    } on SocketException {
      _showMessage(
        'Could not reach the API. Check Wi-Fi, IP address, and firewall.',
      );
    } catch (error) {
      _showMessage(error.toString());
    } finally {
      if (mounted) {
        setState(() => _busy = false);
      }
    }
  }

  void _showMessage(String message) {
    if (!mounted) {
      return;
    }
    setState(() => _lastMessage = message);
    ScaffoldMessenger.of(
      context,
    ).showSnackBar(SnackBar(content: Text(message)));
  }

  @override
  Widget build(BuildContext context) {
    if (_loadingSettings) {
      return const Scaffold(body: Center(child: CircularProgressIndicator()));
    }

    return Scaffold(
      appBar: AppBar(
        title: const Text('M Saude'),
        actions: [
          IconButton(
            tooltip: 'Refresh records',
            onPressed: _busy ? null : _refreshRecords,
            icon: const Icon(Icons.refresh),
          ),
        ],
      ),
      body: SafeArea(
        child: ListView(
          padding: const EdgeInsets.fromLTRB(16, 12, 16, 24),
          children: [
            _ConnectionCard(
              apiBaseController: _apiBaseController,
              tokenController: _tokenController,
              busy: _busy,
              onTest: _testServer,
            ),
            const SizedBox(height: 12),
            _UploadCard(
              busy: _busy,
              file: _selectedFile,
              examTypeController: _examTypeController,
              occurredAt: _occurredAt,
              onCamera: () => _pickImage(ImageSource.camera),
              onGallery: () => _pickImage(ImageSource.gallery),
              onDate: _chooseDate,
              onUpload: _uploadExam,
              onClearDate: () => setState(() => _occurredAt = null),
            ),
            if (_lastMessage != null) ...[
              const SizedBox(height: 12),
              Text(
                _lastMessage!,
                style: TextStyle(
                  color: Theme.of(context).colorScheme.secondary,
                ),
              ),
            ],
            const SizedBox(height: 18),
            Row(
              children: [
                Expanded(
                  child: Text(
                    'Saved exams',
                    style: Theme.of(context).textTheme.titleLarge,
                  ),
                ),
                TextButton.icon(
                  onPressed: _busy ? null : _refreshRecords,
                  icon: const Icon(Icons.sync),
                  label: const Text('Load'),
                ),
              ],
            ),
            const SizedBox(height: 8),
            if (_records.isEmpty)
              const _EmptyRecords()
            else
              for (final record in _records)
                Padding(
                  padding: const EdgeInsets.only(bottom: 10),
                  child: ExamRecordCard(
                    record: record,
                    onShare: () => _openShareSheet(record),
                    onManageShares: () => _openShareManager(record),
                  ),
                ),
          ],
        ),
      ),
    );
  }
}

class _ConnectionCard extends StatelessWidget {
  const _ConnectionCard({
    required this.apiBaseController,
    required this.tokenController,
    required this.busy,
    required this.onTest,
  });

  final TextEditingController apiBaseController;
  final TextEditingController tokenController;
  final bool busy;
  final VoidCallback onTest;

  @override
  Widget build(BuildContext context) {
    return Card(
      child: Padding(
        padding: const EdgeInsets.all(14),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Row(
              children: [
                const Icon(Icons.shield_outlined),
                const SizedBox(width: 8),
                Text(
                  'API connection',
                  style: Theme.of(context).textTheme.titleMedium,
                ),
              ],
            ),
            const SizedBox(height: 12),
            TextField(
              controller: apiBaseController,
              keyboardType: TextInputType.url,
              textInputAction: TextInputAction.next,
              decoration: const InputDecoration(
                labelText: 'API base URL',
                prefixIcon: Icon(Icons.dns_outlined),
              ),
            ),
            const SizedBox(height: 10),
            TextField(
              controller: tokenController,
              obscureText: true,
              decoration: const InputDecoration(
                labelText: 'Patient bearer token',
                prefixIcon: Icon(Icons.key_outlined),
              ),
            ),
            const SizedBox(height: 12),
            Align(
              alignment: Alignment.centerRight,
              child: FilledButton.icon(
                onPressed: busy ? null : onTest,
                icon: const Icon(Icons.wifi_tethering),
                label: const Text('Test'),
              ),
            ),
          ],
        ),
      ),
    );
  }
}

class _UploadCard extends StatelessWidget {
  const _UploadCard({
    required this.busy,
    required this.file,
    required this.examTypeController,
    required this.occurredAt,
    required this.onCamera,
    required this.onGallery,
    required this.onDate,
    required this.onUpload,
    required this.onClearDate,
  });

  final bool busy;
  final XFile? file;
  final TextEditingController examTypeController;
  final DateTime? occurredAt;
  final VoidCallback onCamera;
  final VoidCallback onGallery;
  final VoidCallback onDate;
  final VoidCallback onUpload;
  final VoidCallback onClearDate;

  @override
  Widget build(BuildContext context) {
    return Card(
      child: Padding(
        padding: const EdgeInsets.all(14),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Row(
              children: [
                const Icon(Icons.upload_file_outlined),
                const SizedBox(width: 8),
                Text(
                  'New exam',
                  style: Theme.of(context).textTheme.titleMedium,
                ),
              ],
            ),
            const SizedBox(height: 12),
            if (file != null)
              ClipRRect(
                borderRadius: BorderRadius.circular(8),
                child: Image.file(
                  File(file!.path),
                  height: 180,
                  width: double.infinity,
                  fit: BoxFit.cover,
                ),
              )
            else
              Container(
                height: 120,
                width: double.infinity,
                decoration: BoxDecoration(
                  borderRadius: BorderRadius.circular(8),
                  border: Border.all(
                    color: Theme.of(context).colorScheme.outlineVariant,
                  ),
                ),
                child: const Center(
                  child: Icon(Icons.image_search_outlined, size: 40),
                ),
              ),
            const SizedBox(height: 12),
            Wrap(
              spacing: 8,
              runSpacing: 8,
              children: [
                OutlinedButton.icon(
                  onPressed: busy ? null : onCamera,
                  icon: const Icon(Icons.photo_camera_outlined),
                  label: const Text('Camera'),
                ),
                OutlinedButton.icon(
                  onPressed: busy ? null : onGallery,
                  icon: const Icon(Icons.photo_library_outlined),
                  label: const Text('Gallery'),
                ),
              ],
            ),
            const SizedBox(height: 12),
            TextField(
              controller: examTypeController,
              textInputAction: TextInputAction.done,
              decoration: const InputDecoration(
                labelText: 'Exam type',
                prefixIcon: Icon(Icons.science_outlined),
              ),
            ),
            const SizedBox(height: 10),
            Row(
              children: [
                Expanded(
                  child: OutlinedButton.icon(
                    onPressed: busy ? null : onDate,
                    icon: const Icon(Icons.event_outlined),
                    label: Text(
                      occurredAt == null
                          ? 'Exam date'
                          : formatDate(occurredAt!),
                    ),
                  ),
                ),
                if (occurredAt != null) ...[
                  const SizedBox(width: 8),
                  IconButton(
                    tooltip: 'Clear date',
                    onPressed: busy ? null : onClearDate,
                    icon: const Icon(Icons.close),
                  ),
                ],
              ],
            ),
            const SizedBox(height: 12),
            SizedBox(
              width: double.infinity,
              child: FilledButton.icon(
                onPressed: busy ? null : onUpload,
                icon: busy
                    ? const SizedBox(
                        width: 18,
                        height: 18,
                        child: CircularProgressIndicator(strokeWidth: 2),
                      )
                    : const Icon(Icons.lock_outline),
                label: const Text('Run OCR and save'),
              ),
            ),
          ],
        ),
      ),
    );
  }
}

class _EmptyRecords extends StatelessWidget {
  const _EmptyRecords();

  @override
  Widget build(BuildContext context) {
    return Container(
      padding: const EdgeInsets.all(18),
      decoration: BoxDecoration(
        borderRadius: BorderRadius.circular(8),
        border: Border.all(color: Theme.of(context).colorScheme.outlineVariant),
      ),
      child: const Row(
        children: [
          Icon(Icons.folder_off_outlined),
          SizedBox(width: 10),
          Expanded(child: Text('No exams loaded yet.')),
        ],
      ),
    );
  }
}

class ExamRecordCard extends StatelessWidget {
  const ExamRecordCard({
    super.key,
    required this.record,
    required this.onShare,
    required this.onManageShares,
  });

  final ExamRecord record;
  final VoidCallback onShare;
  final VoidCallback onManageShares;

  @override
  Widget build(BuildContext context) {
    return Card(
      child: Padding(
        padding: const EdgeInsets.all(14),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Row(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                const Icon(Icons.description_outlined),
                const SizedBox(width: 10),
                Expanded(
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: [
                      Text(
                        record.displayName,
                        maxLines: 2,
                        overflow: TextOverflow.ellipsis,
                        style: Theme.of(context).textTheme.titleMedium,
                      ),
                      const SizedBox(height: 4),
                      Text(
                        [
                          if (record.examType.isNotEmpty) record.examType,
                          if (record.occurredAt != null)
                            formatDate(record.occurredAt!),
                          record.ocr.status,
                        ].join(' • '),
                        style: Theme.of(context).textTheme.bodySmall,
                      ),
                    ],
                  ),
                ),
              ],
            ),
            if (record.ocr.text.isNotEmpty) ...[
              const SizedBox(height: 10),
              Text(
                record.ocr.text,
                maxLines: 4,
                overflow: TextOverflow.ellipsis,
              ),
            ],
            const SizedBox(height: 10),
            Wrap(
              spacing: 8,
              runSpacing: 8,
              children: [
                FilledButton.tonalIcon(
                  onPressed: onShare,
                  icon: const Icon(Icons.link),
                  label: const Text('Share'),
                ),
                OutlinedButton.icon(
                  onPressed: onManageShares,
                  icon: const Icon(Icons.manage_accounts_outlined),
                  label: const Text('Access'),
                ),
              ],
            ),
          ],
        ),
      ),
    );
  }
}

class ShareOptionsSheet extends StatefulWidget {
  const ShareOptionsSheet({super.key, required this.record});

  final ExamRecord record;

  @override
  State<ShareOptionsSheet> createState() => _ShareOptionsSheetState();
}

class _ShareOptionsSheetState extends State<ShareOptionsSheet> {
  final _minutesController = TextEditingController(text: '60');
  final _granteeController = TextEditingController();
  ShareScope _scope = ShareScope.partial;
  bool _shareImage = false;
  bool _shareOcr = true;
  bool _shareMetadata = true;

  @override
  void dispose() {
    _minutesController.dispose();
    _granteeController.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    return SafeArea(
      child: Padding(
        padding: EdgeInsets.fromLTRB(
          16,
          16,
          16,
          16 + MediaQuery.of(context).viewInsets.bottom,
        ),
        child: SingleChildScrollView(
          child: Column(
            mainAxisSize: MainAxisSize.min,
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Text(
                'Create share link',
                style: Theme.of(context).textTheme.titleLarge,
              ),
              const SizedBox(height: 12),
              SegmentedButton<ShareScope>(
                segments: const [
                  ButtonSegment(
                    value: ShareScope.partial,
                    icon: Icon(Icons.tune),
                    label: Text('Partial'),
                  ),
                  ButtonSegment(
                    value: ShareScope.total,
                    icon: Icon(Icons.folder_shared_outlined),
                    label: Text('Total'),
                  ),
                ],
                selected: {_scope},
                onSelectionChanged: (value) =>
                    setState(() => _scope = value.first),
              ),
              const SizedBox(height: 12),
              TextField(
                controller: _minutesController,
                keyboardType: TextInputType.number,
                decoration: const InputDecoration(
                  labelText: 'Expires in minutes',
                  prefixIcon: Icon(Icons.timer_outlined),
                ),
              ),
              const SizedBox(height: 10),
              TextField(
                controller: _granteeController,
                decoration: const InputDecoration(
                  labelText: 'Doctor or hospital ID',
                  prefixIcon: Icon(Icons.badge_outlined),
                ),
              ),
              const SizedBox(height: 8),
              if (_scope == ShareScope.partial) ...[
                CheckboxListTile(
                  contentPadding: EdgeInsets.zero,
                  value: _shareOcr,
                  onChanged: (value) =>
                      setState(() => _shareOcr = value ?? false),
                  title: const Text('OCR text'),
                ),
                CheckboxListTile(
                  contentPadding: EdgeInsets.zero,
                  value: _shareImage,
                  onChanged: (value) =>
                      setState(() => _shareImage = value ?? false),
                  title: const Text('Exam image'),
                ),
                CheckboxListTile(
                  contentPadding: EdgeInsets.zero,
                  value: _shareMetadata,
                  onChanged: (value) =>
                      setState(() => _shareMetadata = value ?? false),
                  title: const Text('Exam type and date'),
                ),
              ],
              const SizedBox(height: 12),
              SizedBox(
                width: double.infinity,
                child: FilledButton.icon(
                  onPressed: _submit,
                  icon: const Icon(Icons.verified_user_outlined),
                  label: const Text('Create link'),
                ),
              ),
            ],
          ),
        ),
      ),
    );
  }

  void _submit() {
    final minutes = int.tryParse(_minutesController.text.trim()) ?? 60;
    final fields = <String>{};
    if (_shareOcr) {
      fields.add('ocr_text');
    }
    if (_shareImage) {
      fields.add('image');
    }
    if (_shareMetadata) {
      fields.addAll({'exam_type', 'occurred_at', 'file_name'});
    }
    Navigator.of(context).pop(
      ShareOptions(
        scope: _scope,
        expiresInMinutes: minutes,
        granteeId: _granteeController.text.trim(),
        allowedFields: fields.toList(),
      ),
    );
  }
}

class ShareManagerSheet extends StatefulWidget {
  const ShareManagerSheet({
    super.key,
    required this.client,
    required this.record,
    required this.onMessage,
  });

  final ApiClient client;
  final ExamRecord record;
  final ValueChanged<String> onMessage;

  @override
  State<ShareManagerSheet> createState() => _ShareManagerSheetState();
}

class _ShareManagerSheetState extends State<ShareManagerSheet> {
  late Future<List<ExamShare>> _future;

  @override
  void initState() {
    super.initState();
    _future = widget.client.listShares(widget.record.id);
  }

  Future<void> _reload() async {
    setState(() => _future = widget.client.listShares(widget.record.id));
  }

  Future<void> _revoke(ExamShare share) async {
    await widget.client.revokeShare(widget.record.id, share.id);
    widget.onMessage('Share revoked.');
    await _reload();
  }

  @override
  Widget build(BuildContext context) {
    return SafeArea(
      child: Padding(
        padding: const EdgeInsets.all(16),
        child: Column(
          mainAxisSize: MainAxisSize.min,
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Row(
              children: [
                Expanded(
                  child: Text(
                    'Access links',
                    style: Theme.of(context).textTheme.titleLarge,
                  ),
                ),
                IconButton(
                  tooltip: 'Refresh shares',
                  onPressed: _reload,
                  icon: const Icon(Icons.refresh),
                ),
              ],
            ),
            const SizedBox(height: 8),
            FutureBuilder<List<ExamShare>>(
              future: _future,
              builder: (context, snapshot) {
                if (snapshot.connectionState != ConnectionState.done) {
                  return const Padding(
                    padding: EdgeInsets.all(24),
                    child: Center(child: CircularProgressIndicator()),
                  );
                }
                if (snapshot.hasError) {
                  return Text(snapshot.error.toString());
                }
                final shares = snapshot.data ?? [];
                if (shares.isEmpty) {
                  return const Padding(
                    padding: EdgeInsets.symmetric(vertical: 16),
                    child: Text('No shares created for this exam.'),
                  );
                }
                return ConstrainedBox(
                  constraints: const BoxConstraints(maxHeight: 420),
                  child: ListView.separated(
                    shrinkWrap: true,
                    itemBuilder: (context, index) {
                      final share = shares[index];
                      return ListTile(
                        contentPadding: EdgeInsets.zero,
                        leading: Icon(
                          share.revokedAt == null
                              ? Icons.link_outlined
                              : Icons.link_off_outlined,
                        ),
                        title: Text('${share.scope.name} • ${share.id}'),
                        subtitle: Text(
                          'Expires ${formatDateTime(share.expiresAt)}',
                        ),
                        trailing: share.revokedAt == null
                            ? IconButton(
                                tooltip: 'Revoke share',
                                onPressed: () => _revoke(share),
                                icon: const Icon(Icons.block),
                              )
                            : null,
                      );
                    },
                    separatorBuilder: (context, index) =>
                        const Divider(height: 1),
                    itemCount: shares.length,
                  ),
                );
              },
            ),
          ],
        ),
      ),
    );
  }
}

class ApiClient {
  ApiClient({required this.baseUrl, required this.token});

  final String baseUrl;
  final String token;

  Uri _uri(String path) {
    final base = baseUrl.trim().replaceAll(RegExp(r'/+$'), '');
    return Uri.parse('$base$path');
  }

  Map<String, String> get _authHeaders => {
    'Authorization': 'Bearer ${token.trim()}',
  };

  Future<void> health() async {
    final response = await http
        .get(_uri('/healthz'))
        .timeout(const Duration(seconds: 8));
    _throwIfError(response);
  }

  Future<List<ExamRecord>> listRecords() async {
    final response = await http
        .get(_uri('/v1/exams'), headers: _authHeaders)
        .timeout(const Duration(seconds: 15));
    _throwIfError(response);
    final decoded = jsonDecode(response.body) as Map<String, dynamic>;
    final items = decoded['items'] as List<dynamic>? ?? [];
    return items
        .map((item) => ExamRecord.fromJson(item as Map<String, dynamic>))
        .toList();
  }

  Future<ExamRecord> uploadExam({
    required XFile file,
    required String examType,
    required DateTime? occurredAt,
  }) async {
    final mimeType = lookupMimeType(file.path) ?? 'image/jpeg';
    final request = http.MultipartRequest('POST', _uri('/v1/exams/upload'));
    request.headers.addAll(_authHeaders);
    request.fields['exam_type'] = examType;
    if (occurredAt != null) {
      request.fields['occurred_at'] = formatDate(occurredAt);
    }
    request.files.add(
      await http.MultipartFile.fromPath(
        'file',
        file.path,
        contentType: MediaType.parse(mimeType),
      ),
    );
    final streamed = await request.send().timeout(const Duration(seconds: 90));
    final response = await http.Response.fromStream(streamed);
    _throwIfError(response);
    return ExamRecord.fromJson(
      jsonDecode(response.body) as Map<String, dynamic>,
    );
  }

  Future<ShareResult> createShare(String recordId, ShareOptions options) async {
    final response = await http
        .post(
          _uri('/v1/exams/$recordId/shares'),
          headers: {..._authHeaders, 'Content-Type': 'application/json'},
          body: jsonEncode(options.toJson()),
        )
        .timeout(const Duration(seconds: 15));
    _throwIfError(response);
    return ShareResult.fromJson(
      jsonDecode(response.body) as Map<String, dynamic>,
    );
  }

  Future<List<ExamShare>> listShares(String recordId) async {
    final response = await http
        .get(_uri('/v1/exams/$recordId/shares'), headers: _authHeaders)
        .timeout(const Duration(seconds: 15));
    _throwIfError(response);
    final decoded = jsonDecode(response.body) as Map<String, dynamic>;
    final items = decoded['items'] as List<dynamic>? ?? [];
    return items
        .map((item) => ExamShare.fromJson(item as Map<String, dynamic>))
        .toList();
  }

  Future<void> revokeShare(String recordId, String shareId) async {
    final response = await http
        .delete(
          _uri('/v1/exams/$recordId/shares/$shareId'),
          headers: _authHeaders,
        )
        .timeout(const Duration(seconds: 15));
    _throwIfError(response);
  }

  void _throwIfError(http.Response response) {
    if (response.statusCode >= 200 && response.statusCode < 300) {
      return;
    }
    String message = 'API error ${response.statusCode}';
    try {
      final decoded = jsonDecode(response.body) as Map<String, dynamic>;
      message = decoded['error']?.toString() ?? message;
    } catch (_) {
      if (response.body.isNotEmpty) {
        message = response.body;
      }
    }
    throw ApiException(message);
  }
}

class ExamRecord {
  ExamRecord({
    required this.id,
    required this.patientId,
    required this.fileName,
    required this.contentType,
    required this.sizeBytes,
    required this.sha256,
    required this.examType,
    required this.occurredAt,
    required this.uploadedAt,
    required this.ocr,
  });

  final String id;
  final String patientId;
  final String fileName;
  final String contentType;
  final int sizeBytes;
  final String sha256;
  final String examType;
  final DateTime? occurredAt;
  final DateTime uploadedAt;
  final OcrResult ocr;

  String get displayName => fileName.isEmpty ? id : fileName;

  factory ExamRecord.fromJson(Map<String, dynamic> json) {
    return ExamRecord(
      id: json['id']?.toString() ?? '',
      patientId: json['patient_id']?.toString() ?? '',
      fileName: json['file_name']?.toString() ?? '',
      contentType: json['content_type']?.toString() ?? '',
      sizeBytes: (json['size_bytes'] as num?)?.toInt() ?? 0,
      sha256: json['sha256']?.toString() ?? '',
      examType: json['exam_type']?.toString() ?? '',
      occurredAt: parseDateTime(json['occurred_at']),
      uploadedAt:
          parseDateTime(json['uploaded_at']) ??
          DateTime.fromMillisecondsSinceEpoch(0),
      ocr: OcrResult.fromJson(json['ocr'] as Map<String, dynamic>? ?? {}),
    );
  }
}

class OcrResult {
  OcrResult({
    required this.text,
    required this.status,
    required this.engine,
    required this.error,
  });

  final String text;
  final String status;
  final String engine;
  final String error;

  factory OcrResult.fromJson(Map<String, dynamic> json) {
    return OcrResult(
      text: json['text']?.toString() ?? '',
      status: json['status']?.toString() ?? 'unknown',
      engine: json['engine']?.toString() ?? '',
      error: json['error']?.toString() ?? '',
    );
  }
}

enum ShareScope { partial, total }

class ShareOptions {
  ShareOptions({
    required this.scope,
    required this.expiresInMinutes,
    required this.granteeId,
    required this.allowedFields,
  });

  final ShareScope scope;
  final int expiresInMinutes;
  final String granteeId;
  final List<String> allowedFields;

  Map<String, dynamic> toJson() {
    return {
      'scope': scope.name,
      'expires_in_minutes': expiresInMinutes,
      if (granteeId.isNotEmpty) 'grantee_id': granteeId,
      if (scope == ShareScope.partial) 'allowed_fields': allowedFields,
    };
  }
}

class ShareResult {
  ShareResult({required this.url});

  final String url;

  factory ShareResult.fromJson(Map<String, dynamic> json) {
    return ShareResult(url: json['url']?.toString() ?? '');
  }
}

class ExamShare {
  ExamShare({
    required this.id,
    required this.scope,
    required this.expiresAt,
    required this.revokedAt,
  });

  final String id;
  final ShareScope scope;
  final DateTime expiresAt;
  final DateTime? revokedAt;

  factory ExamShare.fromJson(Map<String, dynamic> json) {
    return ExamShare(
      id: json['id']?.toString() ?? '',
      scope: json['scope'] == 'total' ? ShareScope.total : ShareScope.partial,
      expiresAt:
          parseDateTime(json['expires_at']) ??
          DateTime.fromMillisecondsSinceEpoch(0),
      revokedAt: parseDateTime(json['revoked_at']),
    );
  }
}

class ApiException implements Exception {
  ApiException(this.message);

  final String message;

  @override
  String toString() => message;
}

DateTime? parseDateTime(Object? value) {
  if (value == null) {
    return null;
  }
  return DateTime.tryParse(value.toString())?.toLocal();
}

String formatDate(DateTime value) {
  final local = value.toLocal();
  final year = local.year.toString().padLeft(4, '0');
  final month = local.month.toString().padLeft(2, '0');
  final day = local.day.toString().padLeft(2, '0');
  return '$year-$month-$day';
}

String formatDateTime(DateTime value) {
  final local = value.toLocal();
  final hour = local.hour.toString().padLeft(2, '0');
  final minute = local.minute.toString().padLeft(2, '0');
  return '${formatDate(local)} $hour:$minute';
}
