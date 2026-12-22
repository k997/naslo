import 'incoming_files.dart';

/// Device operations carry local files, never NAS addresses or credentials.
abstract interface class FileActions {
  Future<IncomingFile?> pick();
  Future<IncomingFile?> capture();
  Future<void> present(String path, {required bool share});
}
