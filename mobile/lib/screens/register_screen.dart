import 'package:material_ui/material_ui.dart';
import 'package:provider/provider.dart';
import '../services/auth_service.dart';
import '../services/deployment_service.dart';

class RegisterScreen extends StatefulWidget {
  const RegisterScreen({super.key});

  @override
  State<RegisterScreen> createState() => _RegisterScreenState();
}

class _RegisterScreenState extends State<RegisterScreen> {
  final _nameController = TextEditingController();
  final _emailController = TextEditingController();
  final _phoneController = TextEditingController();
  final _passwordController = TextEditingController();
  final _ninController = TextEditingController();
  final _rankController = TextEditingController();
  final _badgeController = TextEditingController();
  final _domainController = TextEditingController();

  String _selectedRole = 'TACTICAL_COMMAND';
  // The country's own areas, loaded from the server.
  String? _selectedState;
  String? _selectedLGA;
  List<AreaOption> _level1 = const [];
  List<AreaOption> _level2 = const [];
  String _selectedMonarchGrade = 'UNGRADED';

  bool _isLoading = false;
  bool _isSuccess = false;
  String? _error;

  final List<Map<String, String>> _roles = [
    {'value': 'TACTICAL_COMMAND', 'label': 'TACTICAL COMMANDER'},
    {'value': 'STRATEGIC_PLANNER', 'label': 'STRATEGIC PLANNER'},
    {'value': 'CYBER_ANALYST', 'label': 'CYBER ANALYST'},
    {'value': 'TRADITIONAL_RULER', 'label': 'TRADITIONAL RULER'},
  ];

  @override
  void initState() {
    super.initState();
    final deployment = context.read<DeploymentService?>();
    if (deployment != null) {
      deployment.areas(1).then((a) {
        if (mounted) setState(() => _level1 = a);
      });
      deployment.areas(2).then((a) {
        if (mounted) setState(() => _level2 = a);
      });
    }
  }

  DeploymentInfo? get _info => context.watch<DeploymentService?>()?.info;

  /// Roles open to applicants here: traditional rulers only where that
  /// hierarchy is used.
  List<Map<String, String>> _rolesFor(DeploymentInfo? info) => [
        for (final r in _roles)
          if (r['value'] != 'TRADITIONAL_RULER' ||
              (info?.traditionalRulers ?? false))
            r,
      ];

  void _handleRegister() async {
    final info = context.read<DeploymentService?>()?.info;
    if (_level1.isNotEmpty && _selectedState == null) {
      setState(() =>
          _error = 'CHOOSE YOUR ${(info?.level1 ?? 'Region').toUpperCase()}');
      return;
    }
    setState(() {
      _isLoading = true;
      _error = null;
    });

    final success = await context.read<AuthService>().register(
          fullName: _nameController.text,
          email: _emailController.text,
          phoneNumber: _phoneController.text,
          password: _passwordController.text,
          role: _selectedRole,
          nin: (info?.hasIdCheck ?? false) ? _ninController.text : '',
          stateId: _selectedState ?? '',
          lgaId: _selectedLGA ?? '',
          // The agency is assigned by an administrator on approval.
          agencyId: null,
          rank: _rankController.text.isNotEmpty ? _rankController.text : null,
          badgeNumber:
              _badgeController.text.isNotEmpty ? _badgeController.text : null,
          monarchGrade: _selectedRole == 'TRADITIONAL_RULER'
              ? _selectedMonarchGrade
              : null,
          domainTerritory: _selectedRole == 'TRADITIONAL_RULER'
              ? _domainController.text
              : null,
        );

    if (mounted) {
      if (success) {
        setState(() {
          _isLoading = false;
          _isSuccess = true;
        });
      } else {
        setState(() {
          _isLoading = false;
          _error = 'REQUEST FAILED // TRY AGAIN LATER';
        });
      }
    }
  }

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      backgroundColor: const Color(0xFF050505),
      appBar: AppBar(
        backgroundColor: Colors.transparent,
        elevation: 0,
        leading: IconButton(
          icon: const Icon(Icons.arrow_back, color: Color(0xFF00FF95)),
          onPressed: () => Navigator.pop(context),
        ),
      ),
      body: SafeArea(
        child: SingleChildScrollView(
          padding: const EdgeInsets.symmetric(horizontal: 32.0),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              const SizedBox(height: 20),
              _buildHeader(),
              const SizedBox(height: 40),
              if (_isSuccess) _buildSuccessState() else _buildForm(),
              const SizedBox(height: 40),
            ],
          ),
        ),
      ),
    );
  }

  Widget _buildHeader() {
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        const Text(
          'ACCESS\nREQUEST',
          style: TextStyle(
            color: Colors.white,
            fontSize: 40,
            fontWeight: FontWeight.w900,
            height: 1.0,
            letterSpacing: -1.5,
          ),
        ),
        const SizedBox(height: 12),
        Text(
          'IDENTITY VERIFICATION REQUIRED FOR COMMAND ACCESS',
          style: TextStyle(
            color: Colors.white.withValues(alpha: 0.3),
            fontSize: 10,
            fontWeight: FontWeight.bold,
            letterSpacing: 1.0,
          ),
        ),
      ],
    );
  }

  Widget _buildForm() {
    return Column(
      children: [
        _buildInputField(
          controller: _nameController,
          label: 'FULL NAME',
          hint: 'Your full name',
          icon: Icons.person_outline,
        ),
        const SizedBox(height: 24),
        _buildInputField(
          controller: _emailController,
          label: 'EMAIL ADDRESS',
          hint: 'Your official email',
          icon: Icons.email_outlined,
          keyboardType: TextInputType.emailAddress,
        ),
        const SizedBox(height: 24),
        _buildInputField(
          controller: _phoneController,
          label: 'PHONE NUMBER',
          hint: _info?.phoneHint ?? '+…',
          icon: Icons.phone_android,
          keyboardType: TextInputType.phone,
        ),
        const SizedBox(height: 24),
        if (_info?.hasIdCheck ?? false) ...[
          _buildInputField(
            controller: _ninController,
            label: '${_info!.idCode} (IDENTIFICATION)',
            hint: _info!.idHint,
            icon: Icons.badge_outlined,
            keyboardType: _info!.idNumeric
                ? TextInputType.number
                : TextInputType.visiblePassword,
          ),
          const SizedBox(height: 24),
        ],
        _buildLocationPickers(),
        const SizedBox(height: 24),
        _buildRolePicker(),
        if (_selectedRole == 'TACTICAL_COMMAND' ||
            _selectedRole == 'CYBER_ANALYST') ...[
          const SizedBox(height: 12),
          Text(
            'Your agency is assigned by an administrator when your request is approved.',
            style: TextStyle(
                color: Colors.white.withValues(alpha: 0.4), fontSize: 12),
          ),
          const SizedBox(height: 24),
          Row(
            children: [
              Expanded(
                child: _buildInputField(
                  controller: _rankController,
                  label: 'OFFICIAL RANK',
                  hint: 'Captain / Sergeant',
                  icon: Icons.military_tech_outlined,
                ),
              ),
              const SizedBox(width: 16),
              Expanded(
                child: _buildInputField(
                  controller: _badgeController,
                  label: 'BADGE NUMBER',
                  hint: 'e.g. 9921',
                  icon: Icons.verified_user_outlined,
                ),
              ),
            ],
          ),
        ],
        if (_selectedRole == 'TRADITIONAL_RULER') ...[
          const SizedBox(height: 24),
          _buildPicker(
            label: 'MONARCH GRADE',
            value: _selectedMonarchGrade,
            items: [
              {'value': '1ST_CLASS', 'label': '1ST CLASS (EMIR/OBA)'},
              {'value': '2ND_CLASS', 'label': '2ND CLASS'},
              {'value': '3RD_CLASS', 'label': '3RD CLASS'},
              {'value': 'UNGRADED', 'label': 'UNGRADED'},
            ],
            onChanged: (val) => setState(() => _selectedMonarchGrade = val!),
          ),
          const SizedBox(height: 24),
          _buildInputField(
            controller: _domainController,
            label: 'DOMAIN / TERRITORY',
            hint: 'e.g. your emirate or kingdom',
            icon: Icons.map_outlined,
          ),
        ],
        _buildInputField(
          controller: _passwordController,
          label: 'DESIRED PASSWORD',
          hint: '••••••••',
          icon: Icons.lock_outline,
          isPassword: true,
        ),
        if (_error != null) _buildError(),
        const SizedBox(height: 48),
        _buildSubmitButton(),
      ],
    );
  }

  Widget _buildInputField({
    required TextEditingController controller,
    required String label,
    required String hint,
    required IconData icon,
    bool isPassword = false,
    TextInputType keyboardType = TextInputType.text,
  }) {
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        Text(
          label,
          style: TextStyle(
            color: Colors.white.withValues(alpha: 0.4),
            fontSize: 10,
            fontWeight: FontWeight.bold,
            letterSpacing: 1.5,
          ),
        ),
        const SizedBox(height: 8),
        TextField(
          controller: controller,
          obscureText: isPassword,
          keyboardType: keyboardType,
          style:
              const TextStyle(color: Colors.white, fontWeight: FontWeight.bold),
          decoration: InputDecoration(
            prefixIcon: Icon(icon, color: const Color(0xFF00FF95), size: 20),
            hintText: hint,
            hintStyle: TextStyle(color: Colors.white.withValues(alpha: 0.1)),
            filled: true,
            fillColor: Colors.white.withValues(alpha: 0.03),
            enabledBorder: OutlineInputBorder(
              borderRadius: BorderRadius.circular(12),
              borderSide:
                  BorderSide(color: Colors.white.withValues(alpha: 0.1)),
            ),
            focusedBorder: OutlineInputBorder(
              borderRadius: BorderRadius.circular(12),
              borderSide:
                  const BorderSide(color: Color(0xFF00FF95), width: 1.5),
            ),
          ),
        ),
      ],
    );
  }

  Widget _buildLocationPickers() {
    final info = _info;
    final districts = [
      for (final a in _level2)
        if (_selectedState == null || a.parentId == _selectedState) a,
    ];
    return Row(
      children: [
        Expanded(
          child: _buildPicker(
            label: (info?.level1 ?? 'Region').toUpperCase(),
            value: _selectedState,
            hint: 'SELECT',
            items: [
              for (final a in _level1) {'value': a.id, 'label': a.name},
            ],
            onChanged: (val) => setState(() {
              _selectedState = val;
              _selectedLGA = null;
            }),
          ),
        ),
        const SizedBox(width: 16),
        Expanded(
          child: _buildPicker(
            label: (info?.level2 ?? 'District').toUpperCase(),
            value: _selectedLGA,
            hint: 'SELECT',
            items: [
              for (final a in districts) {'value': a.id, 'label': a.name},
            ],
            onChanged: (val) => setState(() => _selectedLGA = val),
          ),
        ),
      ],
    );
  }

  Widget _buildPicker({
    required String label,
    required String? value,
    required List<Map<String, String>> items,
    required void Function(String?) onChanged,
    String? hint,
  }) {
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        Text(
          label,
          style: TextStyle(
            color: Colors.white.withValues(alpha: 0.4),
            fontSize: 10,
            fontWeight: FontWeight.bold,
            letterSpacing: 1.5,
          ),
        ),
        const SizedBox(height: 8),
        Container(
          padding: const EdgeInsets.symmetric(horizontal: 12),
          decoration: BoxDecoration(
            color: Colors.white.withValues(alpha: 0.03),
            borderRadius: BorderRadius.circular(12),
            border: Border.all(color: Colors.white.withValues(alpha: 0.1)),
          ),
          child: DropdownButtonHideUnderline(
            child: DropdownButton<String>(
              value: value,
              hint: hint != null
                  ? Text(hint,
                      style: TextStyle(
                          color: Colors.white.withValues(alpha: 0.1),
                          fontSize: 13))
                  : null,
              isExpanded: true,
              dropdownColor: const Color(0xFF0A0A0A),
              style: const TextStyle(
                  color: Colors.white,
                  fontWeight: FontWeight.bold,
                  fontSize: 13),
              icon: const Icon(Icons.keyboard_arrow_down,
                  color: Color(0xFF00FF95)),
              items: items.map((item) {
                return DropdownMenuItem<String>(
                  value: item['value'],
                  child: Text(item['label']!),
                );
              }).toList(),
              onChanged: onChanged,
            ),
          ),
        ),
      ],
    );
  }

  Widget _buildRolePicker() {
    return _buildPicker(
      label: 'FUNCTIONAL ROLE',
      value: _selectedRole,
      items: _rolesFor(_info),
      onChanged: (val) {
        if (val != null) setState(() => _selectedRole = val);
      },
    );
  }

  Widget _buildError() {
    return Padding(
      padding: const EdgeInsets.only(top: 16.0),
      child: Text(
        _error!,
        style: const TextStyle(
            color: Color(0xFFFF003C),
            fontSize: 10,
            fontWeight: FontWeight.bold),
      ),
    );
  }

  Widget _buildSubmitButton() {
    return SizedBox(
      width: double.infinity,
      height: 56,
      child: ElevatedButton(
        onPressed: _isLoading ? null : _handleRegister,
        style: ElevatedButton.styleFrom(
          backgroundColor: const Color(0xFF00FF95),
          foregroundColor: Colors.black,
          shape:
              RoundedRectangleBorder(borderRadius: BorderRadius.circular(12)),
        ),
        child: _isLoading
            ? const CircularProgressIndicator(color: Colors.black)
            : const Text('SUBMIT FOR APPROVAL',
                style:
                    TextStyle(fontWeight: FontWeight.w900, letterSpacing: 1.5)),
      ),
    );
  }

  Widget _buildSuccessState() {
    return Center(
      child: Column(
        children: [
          const Icon(Icons.check_circle_outline,
              color: Color(0xFF00FF95), size: 80),
          const SizedBox(height: 24),
          const Text(
            'REQUEST FILED',
            style: TextStyle(
                color: Colors.white, fontSize: 24, fontWeight: FontWeight.w900),
          ),
          const SizedBox(height: 16),
          Text(
            'YOUR IDENTITY IS BEING VERIFIED.\nACCESS WILL BE GRANTED UPON APPROVAL.',
            textAlign: TextAlign.center,
            style: TextStyle(
                color: Colors.white.withValues(alpha: 0.5),
                fontSize: 12,
                height: 1.5),
          ),
          const SizedBox(height: 48),
          SizedBox(
            width: double.infinity,
            height: 56,
            child: OutlinedButton(
              onPressed: () => Navigator.pop(context),
              style: OutlinedButton.styleFrom(
                side: const BorderSide(color: Color(0xFF00FF95)),
                shape: RoundedRectangleBorder(
                    borderRadius: BorderRadius.circular(12)),
              ),
              child: const Text('RETURN TO LOGIN',
                  style: TextStyle(
                      color: Color(0xFF00FF95), fontWeight: FontWeight.w900)),
            ),
          ),
        ],
      ),
    );
  }
}
