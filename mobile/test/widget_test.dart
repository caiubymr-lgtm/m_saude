import 'package:flutter_test/flutter_test.dart';
import 'package:m_saude_mobile/main.dart';
import 'package:shared_preferences/shared_preferences.dart';

void main() {
  testWidgets('renders the exam vault home screen', (tester) async {
    SharedPreferences.setMockInitialValues({});

    await tester.pumpWidget(const MSaudeApp());
    await tester.pump();

    expect(find.text('M Saude'), findsOneWidget);
    expect(find.text('API connection'), findsOneWidget);
    expect(find.text('New exam'), findsOneWidget);
  });
}
